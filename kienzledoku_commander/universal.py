"""OpenAI-compatible text and WAV endpoints sharing Commander's scheduler and auth."""
from email import policy
from email.parser import BytesParser
import hashlib
import io
import json
import os
import re
import time
from urllib.request import Request
import wave

from .benchmark_api import raw_llm
from .errors import BackendFailure, CommanderError, InvalidRequest, PayloadTooLarge

PREFIX = "/universal/v1"
CHAT = PREFIX + "/chat/completions"
AUDIO = PREFIX + "/audio/transcriptions"
MODELS = PREFIX + "/models"
MAX_UPLOAD = 25 * 1024 * 1024
MAX_STREAM = 32 * 1024 * 1024


def model_list(server):
    """Same choices as Record, including individually selectable installed models."""
    cfg = server.commander.settings
    if "llm" not in cfg.enabled_roles:
        return []
    if cfg.remote_llm_url:
        options = server.model_options or server.profiles
    else:
        options = getattr(cfg, "record_models", lambda: [])() or [
            dict(id=q, label=cfg.model(q).label, default=q == cfg.default)
            for q in cfg.allowed
        ]
    return [dict(option, object="model", created=0, owned_by="kienzledoku")
            for option in sorted(options, key=lambda x: not x.get("default"))]


def validate_format(fmt):
    if fmt in ({"type": "text"}, {"type": "json_object"}):
        return
    if not isinstance(fmt, dict) or set(fmt) != {"type", "json_schema"} or fmt["type"] != "json_schema":
        raise InvalidRequest()
    spec = fmt["json_schema"]
    if (not isinstance(spec, dict) or set(spec) - {"schema", "name", "strict", "description"}
            or not isinstance(spec.get("name"), str) or not re.fullmatch(r"[a-zA-Z0-9_-]{1,64}", spec["name"])
            or type(spec.get("strict", False)) is not bool or not isinstance(spec.get("description", ""), str)
            or not isinstance(spec.get("schema"), dict) or not spec["schema"]):
        raise InvalidRequest()
    # Do not let a backend fetch external references from a client-supplied schema.
    pending = [spec["schema"]]
    while pending:
        item = pending.pop()
        if isinstance(item, dict):
            for key, value in item.items():
                if key in ("$ref", "$dynamicRef", "$recursiveRef") and not (
                        isinstance(value, str) and value.startswith("#/")):
                    raise InvalidRequest()
            pending.extend(item.values())
        elif isinstance(item, list):
            pending.extend(item)


def chat_request(value):
    """Validate a narrow text-only subset before requesting any model change."""
    value = dict(value)
    model = value.pop("model", None)
    stream = value.pop("stream", False)
    if not isinstance(model, str) or not model or type(stream) is not bool:
        raise InvalidRequest()
    if "max_completion_tokens" in value:
        if "max_tokens" in value:
            raise InvalidRequest()
        value["max_tokens"] = value.pop("max_completion_tokens")
    if type(value.get("n", 1)) is not int or value.pop("n", 1) != 1:
        raise InvalidRequest()
    if "model_id" in value or "request_id" in value:
        raise InvalidRequest()
    options = value.pop("stream_options", {})
    if (not isinstance(options, dict) or set(options) - {"include_usage"}
            or type(options.get("include_usage", False)) is not bool or (options and not stream)):
        raise InvalidRequest()
    fmt = value.pop("response_format", {"type": "text"})
    validate_format(fmt)
    # Share the numeric and message limits with the existing raw inference path.
    try:
        payload = raw_llm(value)
    except OverflowError:
        raise InvalidRequest() from None
    if fmt["type"] != "text":
        payload["response_format"] = fmt
    if stream:
        payload["stream"] = True
        if options:
            payload["stream_options"] = options
    try:
        json.dumps(payload, allow_nan=False, ensure_ascii=False).encode("utf-8")
    except (ValueError, RecursionError):
        raise InvalidRequest() from None
    return model, payload


def transcription_request(content_type, body):
    """Rebuild the worker request without forwarding filenames or arbitrary fields."""
    try:
        msg = BytesParser(policy=policy.default).parsebytes(
            b"Content-Type: " + content_type.encode("ascii") + b"\r\nMIME-Version: 1.0\r\n\r\n" + body)
        fields = {}
        for part in msg.iter_parts():
            name = part.get_param("name", header="content-disposition")
            if name in fields or name not in ("file", "model", "language", "response_format", "temperature"):
                raise InvalidRequest()
            data = part.get_payload(decode=True)
            if not data:
                raise InvalidRequest()
            fields[name] = data if name == "file" else data.decode("ascii")
        if msg.defects or fields.get("model") != "whisper-1" or float(fields.get("temperature", "0")) != 0:
            raise InvalidRequest()
        lang = fields.get("language")
        if lang is not None and not re.fullmatch("[a-z]{2,3}", lang):
            raise InvalidRequest()
        fmt = fields.get("response_format", "json")
        if fmt not in ("json", "text"):
            raise InvalidRequest()
        audio = fields["file"]
        if len(audio) > MAX_UPLOAD:
            raise PayloadTooLarge()
        with wave.open(io.BytesIO(audio), "rb") as wav:
            n = wav.getnframes()
            if ((wav.getnchannels(), wav.getsampwidth(), wav.getframerate(), wav.getcomptype())
                    != (1, 2, 16000, "NONE") or not 0 < n <= len(audio) // 2 or len(wav.readframes(n)) != n * 2):
                raise InvalidRequest()
    except (ValueError, TypeError, KeyError, wave.Error, EOFError):
        raise InvalidRequest() from None
    # Stable worker body for retries bearing the same Idempotency-Key.
    boundary = hashlib.sha256(audio).hexdigest()
    marker = b"--" + boundary.encode()
    data = (marker + b'\r\nContent-Disposition: form-data; name="file"; filename="audio.wav"\r\n'
            b"Content-Type: audio/wav\r\n\r\n" + audio + b"\r\n" + marker +
            b'\r\nContent-Disposition: form-data; name="language"\r\n\r\n' +
            (lang or "whisper-auto").encode() + b"\r\n" + marker + b"--\r\n")
    return {"body": data, "content_type": "multipart/form-data; boundary=" + boundary,
            "query": "", "universal": True}, fmt


class Stream:
    """The inference thread writes real SSE chunks. Never replay a partial answer."""
    def __init__(self, handler):
        self.handler = handler
        self.started = False
        self.closed = False

    def send(self, value):
        if self.closed:
            return
        try:
            if not self.started:
                self.started = True
                self.handler.send_response(200)
                self.handler.send_header("Content-Type", "text/event-stream; charset=utf-8")
                self.handler.send_header("Cache-Control", "no-store")
                self.handler.send_header("Connection", "close")
                self.handler.end_headers()
                self.handler.close_connection = True
            data = b"[DONE]" if value is None else json.dumps(value, allow_nan=False).encode()
            self.handler.wfile.write(b"data: " + data + b"\n\n")
            self.handler.wfile.flush()
        except OSError:
            self.closed = True


def stream_response(runtime, url, request, job, headers):
    req = Request(url, data=json.dumps(request).encode(),
                  headers={**headers, "Content-Type": "application/json", "Accept": "text/event-stream"})
    total = 0
    finished = False
    try:
        with runtime.http.open(req, timeout=runtime.settings.backend_timeout) as response:
            if response.headers.get_content_type() != "text/event-stream":
                raise BackendFailure()
            while not job.stream.closed:
                line = response.readline(MAX_STREAM - total + 1)
                total += len(line)
                if not line or total > MAX_STREAM:
                    raise BackendFailure()
                if not line.startswith(b"data:"):
                    continue
                data = line[5:].strip()
                if data == b"[DONE]":
                    if not finished:
                        raise BackendFailure()
                    break
                chunk = json.loads(data)
                if not isinstance(chunk, dict) or not isinstance(chunk.get("choices"), list) or "error" in chunk:
                    raise BackendFailure()
                if chunk["choices"]:
                    choice = chunk["choices"][0]
                    if not isinstance(choice.get("delta"), dict):
                        raise BackendFailure()
                    if choice.get("finish_reason"):
                        finished = True
                if not runtime.settings.remote_llm_url:
                    chunk["model"] = job.quality
                chunk["object"] = "chat.completion.chunk"
                job.stream.send(chunk)
    except (ValueError, OSError, TypeError, AttributeError):
        raise BackendFailure() from None
    return {}


def infer(runtime, job):
    cfg = runtime.settings
    request = dict(job.payload["llm"])
    headers = {}
    if cfg.remote_llm_url:
        if job.payload.get("hop"):
            raise BackendFailure()
        url = cfg.remote_llm_url.rstrip("/") + CHAT
        request["model"] = job.quality
        headers["X-Kienzledoku-Commander-Hop"] = "1"
        token = os.environ.get(cfg.remote_llm_token_env)
        if token:
            headers["Authorization"] = "Bearer " + token
    else:
        url = cfg.llm_url.rstrip("/") + "/v1/chat/completions"
        request.update(model=cfg.runtime_quality(job.quality), cache_prompt=False)
    if job.stream is not None:
        return stream_response(runtime, url, request, job, headers)
    request["stream"] = False
    value = runtime._http(url, json.dumps(request).encode(), extra_headers=headers)
    try:
        choice = value["choices"][0]
        if not isinstance(choice["message"]["content"], str) or choice["finish_reason"] not in ("stop", "length"):
            raise BackendFailure()
        if request.get("response_format") and choice["finish_reason"] == "stop":
            json.loads(choice["message"]["content"])
        value.setdefault("id", "chatcmpl-" + job.id)
        value.setdefault("created", int(time.time()))
        value["object"] = "chat.completion"
        value["model"] = value.get("model", job.quality) if cfg.remote_llm_url else job.quality
        result = {"completion": value}
        if cfg.remote_llm_url:
            result["remote_commander"] = value.get("commander", {})
        return result
    except (TypeError, IndexError, KeyError, ValueError):
        raise BackendFailure() from None


def dispatch(handler, path, post, hop):
    server = handler.server
    commander = server.commander
    cfg = commander.settings
    if path == AUDIO and post:
        if hop or handler.headers.get_content_type() != "multipart/form-data":
            raise InvalidRequest()
        payload, fmt = transcription_request(handler.headers["Content-Type"], handler._body(MAX_UPLOAD + 65536))
        result = commander.submit("asr", payload, request_id=handler._id()).future.result()
        if not isinstance(result.get("text"), str):
            raise BackendFailure()
        if fmt == "json":
            handler._send(200, {"text": result["text"]})
        else:
            body = result["text"].encode()
            handler.send_response(200)
            handler.send_header("Content-Type", "text/plain; charset=utf-8")
            handler.send_header("Content-Length", str(len(body)))
            handler.send_header("Cache-Control", "no-store")
            handler.end_headers()
            handler.wfile.write(body)
        return
    if (path, post) not in ((MODELS, False), (CHAT, True)):
        handler._send(404, {"error": {"code": "not_found", "message": "Unbekannter Endpunkt."}})
        return
    if hop and cfg.remote_llm_url:
        raise InvalidRequest()
    server.refresh_remote()
    models = model_list(server)
    if not post:
        handler._send(200, {"object": "list", "data": models})
        return
    model, request = chat_request(handler._json())
    if model not in {m["id"] for m in models} and model not in (
            commander.runtime.remote_allowed if cfg.remote_llm_url else cfg.allowed):
        raise InvalidRequest("Dieses Modell ist nicht verfügbar.")
    payload = {"llm": request, "universal": True, "hop": bool(hop)}
    stream = Stream(handler) if request.get("stream") else None
    try:
        # A live socket cannot be shared with a second request from the idempotency cache.
        job = commander.submit("llm", payload, model, None if stream else handler._id(), stream=stream)
        result = job.future.result()
    except CommanderError:
        if stream is None or not stream.started:
            raise
        stream.send({"error": {"code": "stream_interrupted", "message": "Antwort unvollständig."}})
        stream.send(None)
        return
    if stream:
        stream.send(None)
    else:
        handler._send(200, dict(result["completion"], commander=result["commander"]))
