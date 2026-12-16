"""Local wire-level contract, no downloaded models, patient data or live servers."""
import json
import os
from pathlib import Path
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch
from urllib.request import Request, urlopen
from urllib.error import HTTPError

from test_commander import RuntimeDouble, eventually
from test_commander_api import DOC, synthetic_wav
from kienzledoku_commander import universal
from kienzledoku_commander.api import API
from kienzledoku_commander.config import Settings
from kienzledoku_commander.runtime import Runtime
from kienzledoku_commander.scheduler import Commander
from kienzledoku_commander_client import CommanderClient
from kienzledoku_document import multilingual_template

MESSAGES = [{"role": "system", "content": "Übersetze kurz."}, {"role": "user", "content": "Guten Morgen!"}]
CHAT = dict(model="gruendlich", messages=MESSAGES)


class Backend(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        raw = self.rfile.read(int(self.headers["Content-Length"]))
        if self.path == "/v1/asr/final-block":
            self.server.audio = (self.headers["Content-Type"], raw)
            return self.reply({"text": "Testäußerung", "internal": "private"})
        if self.path != "/v1/chat/completions":
            return self.send_error(404)
        request = json.loads(raw)
        self.server.calls.append(request)
        base = dict(id="chatcmpl-test", model=request["model"], created=1)
        if request.get("stream"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            for word, stop in [("Gün", None), ("aydın", None), ("", "stop")]:
                data = dict(base, choices=[dict(index=0, finish_reason=stop, delta={"content": word})])
                self.wfile.write(b"data: " + json.dumps(data).encode() + b"\n\n")
                self.wfile.flush()
                if word == "Gün":
                    self.server.first.set()
                    self.server.resume.wait(4)
                    if self.server.truncate:
                        return
            self.wfile.write(b"data: [DONE]\n\n")
            return
        text = "Günaydın"
        if request.get("response_format"):
            text = json.dumps(DOC if request["messages"][0]["content"].startswith("Praxis")
                              else {"typ": "Brief"})
        self.reply(dict(base, choices=[dict(index=0, finish_reason="stop",
                                             message={"role": "assistant", "content": text})]))

    def reply(self, body):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())


class WireTests(unittest.TestCase):
    def serve(self, server):
        thread = threading.Thread(target=server.serve_forever, args=(.02,))
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        return "http://127.0.0.1:%s" % server.server_port

    def commander(self, cfg):
        runtime = RuntimeDouble(cfg)
        # Only the model lifecycle is synthetic. Use the actual HTTP and parsing paths.
        transport = Runtime(cfg)
        runtime.infer = transport.infer
        runtime.remote_get = transport.remote_get
        commander = Commander(cfg, runtime)
        self.addCleanup(commander.close)
        self.assertTrue(commander.wait_ready(4))
        return self.serve(API(("127.0.0.1", 0), commander))

    def setUp(self):
        td = tempfile.TemporaryDirectory()
        self.addCleanup(td.cleanup)
        self.root = Path(td.name)
        self.prompt = self.root / "prompt.txt"
        self.prompt.write_text("Praxis Deutsch\n")
        (self.root / "prompt_multilingual.txt").write_text("Praxis Übersetzung")
        self.backend = ThreadingHTTPServer(("127.0.0.1", 0), Backend)
        self.backend.calls = []
        self.backend.first = threading.Event()
        self.backend.resume = threading.Event()
        self.backend.truncate = False
        url = self.serve(self.backend)
        self.addCleanup(self.backend.resume.set)
        self.cfg = Settings(tier=24, auth_enabled=True, prompt_path=str(self.prompt), llm_url=url, asr_url=url)
        with patch.dict(os.environ, KIENZLEDOKU_COMMANDER_TOKEN="test-token"):
            self.base = self.commander(self.cfg)

    def call(self, path, body=None, token="test-token", base=None, content="application/json"):
        headers = {"Content-Type": content}
        if token:
            headers["Authorization"] = "Bearer " + token
        if isinstance(body, dict):
            body = json.dumps(body).encode()
        try:
            return urlopen(Request((base or self.base) + path, body, headers), timeout=5)
        except HTTPError as exc:
            return exc

    def success(self, *args, **kwargs):
        with self.call(*args, **kwargs) as result:
            value = json.load(result)
            self.assertEqual(result.status, 200, value)
            return value

    def test_auth_available_models_and_unmodified_chat(self):
        for path, body in [(universal.MODELS, None), (universal.CHAT, CHAT), (universal.AUDIO, b"bad")]:
            for token in [None, "not-valid"]:
                with self.call(path, body, token=token) as response:
                    self.assertEqual(401, response.status)
        listing = self.success(universal.MODELS)
        self.assertEqual([m["id"] for m in listing["data"]], ["gruendlich", "sehr_gruendlich"])
        result = self.success(universal.CHAT, CHAT)
        self.assertEqual(result["choices"][0]["message"]["content"], "Günaydın")
        self.assertEqual(self.backend.calls[-1]["messages"], MESSAGES)
        self.assertNotIn("response_format", self.backend.calls[-1])
        self.assertEqual(result["model"], "gruendlich")
        with self.call("/v1/chat/completions", CHAT) as response:
            self.assertNotEqual(response.status, 200)
        self.assertEqual(len(self.backend.calls), 1)

    def test_invalid_input_never_reaches_backend(self):
        for change in (dict(model="missing"), dict(stream=1), dict(n=2), dict(temperature=float("nan")),
                       dict(recording_finalized=True), dict(max_tokens=0), dict(messages=[]), dict(model_id="x"),
                       dict(response_format={"type": "json_schema", "json_schema": {
                           "name": "x", "schema": {"$ref": "https://example.invalid/s"}}})):
            with self.call(universal.CHAT, dict(CHAT, **change)) as response:
                self.assertEqual(400, response.status, change)
                self.assertNotIn("Morgen", response.read().decode())
        self.assertEqual(self.backend.calls, [])

    def test_schema_forwarded_without_document_contract(self):
        schema = {"type": "json_schema", "json_schema": {"name": "test", "strict": True,
                  "schema": {"type": "object", "properties": {"typ": {"type": "string"}},
                             "required": ["typ"], "additionalProperties": False}}}
        result = self.success(universal.CHAT, dict(CHAT, response_format=schema, max_completion_tokens=120))
        self.assertEqual(json.loads(result["choices"][0]["message"]["content"]), {"typ": "Brief"})
        self.assertEqual(self.backend.calls[-1]["response_format"], schema)
        self.assertEqual(self.backend.calls[-1]["max_tokens"], 120)

    def test_templates_independent_and_legacy_unmodified(self):
        client = CommanderClient(self.base, token_override="test-token")
        settings = client.documentation_settings()
        self.assertTrue(settings["prompt"].startswith("Praxis Deutsch\n\nUnveränderlicher"))
        self.assertTrue(settings["multilingual_prompt"].startswith("Praxis Übersetzung\n\nUnveränderlicher"))
        self.assertEqual(settings["multilingual_prompt"].split("\n\n", 1)[1], settings["prompt"].split("\n\n", 1)[1])
        for multi in [False, True, False]:
            result, _ = client.extract("Patient", "auto", client.profiles(), recording_finalized=True,
                                       multilingual=multi)
            self.assertEqual(result, DOC)
            self.assertEqual(self.backend.calls[-1]["messages"][0]["content"],
                             settings["multilingual_prompt" if multi else "prompt"])
        with self.call("/v1/documentation/extract", dict(transcript="X", recording_finalized=True,
                                                         prompt_profile="unknown")) as response:
            self.assertEqual(400, response.status)
        (self.root / "prompt_multilingual.txt").unlink()
        base = self.commander(Settings(prompt_path=str(self.prompt)))
        settings = self.success("/v1/documentation/settings", token=None, base=base)
        self.assertTrue(settings["multilingual_prompt"].startswith(multilingual_template(self.prompt.read_text())))
        self.success(universal.MODELS, token="placeholder", base=base)

    def test_remote_llm_uses_its_own_token_and_prompt(self):
        cfg = Settings(prompt_path=str(self.prompt), remote_llm_url=self.base)
        with patch.dict(os.environ, KIENZLEDOKU_REMOTE_LLM_TOKEN="test-token"):
            base = self.commander(cfg)
            result = self.success(universal.CHAT, CHAT, base=base, token=None)
            self.assertEqual(result["choices"][0]["message"]["content"], "Günaydın")
            self.assertEqual(self.backend.calls[-1]["messages"], MESSAGES)
            self.success("/v1/documentation/extract", dict(transcript="X", recording_finalized=True,
                         prompt_profile="multilingual"), base=base, token=None)
            self.assertTrue(self.backend.calls[-1]["messages"][0]["content"].startswith("Praxis Übersetzung"))

    def test_live_sse_chunk_before_backend_finishes(self):
        with self.call(universal.CHAT, dict(CHAT, stream=True)) as response:
            self.assertEqual(response.headers.get_content_type(), "text/event-stream")
            first = response.readline()
            self.assertTrue(self.backend.first.is_set())
            self.assertEqual(json.loads(first[6:])["choices"][0]["delta"]["content"], "Gün")
            self.backend.resume.set()
            tail = response.read()
            self.assertIn(b"[DONE]", tail)
            self.assertIn(b'"finish_reason": "stop"', tail)

    def test_interrupted_stream_no_second_answer(self):
        self.backend.truncate = True
        self.backend.resume.set()
        with self.call(universal.CHAT, dict(CHAT, model="sehr_gruendlich", stream=True)) as response:
            self.assertIn(b"stream_interrupted", response.read())
        self.assertEqual(len(self.backend.calls), 1)

    def test_wav_validation_and_response(self):
        from kienzledoku_asr_v6 import _multipart_final_block
        from test_multilingual import parsed
        for audio, status in [(synthetic_wav(), 200), (b"not a wav", 400)]:
            data, mime = _multipart_final_block(audio, "fr")
            data = (data[:data.index(b"\r\n")] + b'\r\nContent-Disposition: form-data; name="model"\r\n\r\n'
                    b'whisper-1\r\n' + data)
            with self.call(universal.AUDIO, data, content=mime) as response:
                self.assertEqual(response.status, status)
                if status == 200:
                    self.assertEqual(json.load(response), {"text": "Testäußerung"})
                    self.assertEqual(parsed(*reversed(self.backend.audio)), ("fr", "fr"))

    def test_official_sdk_when_available(self):
        try:
            from openai import OpenAI
        except ImportError:
            self.skipTest("Optional OpenAI SDK missing")
        with OpenAI(api_key="test-token", base_url=self.base + universal.PREFIX, max_retries=0, timeout=6) as client:
            model = client.models.list().data[0].id
            result = client.chat.completions.create(model=model, messages=MESSAGES)
            self.assertEqual(result.choices[0].message.content, "Günaydın")
            self.backend.resume.set()
            stream = client.chat.completions.create(model=model, messages=MESSAGES, stream=True)
            self.assertEqual("".join(c.choices[0].delta.content or "" for c in stream), "Günaydın")
            result = client.audio.transcriptions.create(model="whisper-1", file=("sample.wav", synthetic_wav()))
            self.assertEqual(result.text, "Testäußerung")
            from test_multilingual import parsed
            self.assertEqual(parsed(*reversed(self.backend.audio)), (None, None))


class QueueTests(unittest.TestCase):
    def test_record_precedes_queued_universal_request(self):
        cfg = Settings(tier=8)
        runtime = RuntimeDouble(cfg)
        cmd = Commander(cfg, runtime)
        self.addCleanup(cmd.close)
        runtime.holds = {key: threading.Event() for key in ["running", "record"]}
        for barrier in runtime.holds.values():
            self.addCleanup(barrier.set)
        cmd.submit("llm", {"universal": True}, request_id="running")
        eventually(lambda: "running" in runtime.started)
        later = cmd.submit("llm", {"universal": True}, request_id="later")
        cmd.submit("llm", {}, request_id="record")
        runtime.holds["running"].set()
        eventually(lambda: "record" in runtime.started)
        self.assertNotIn("later", runtime.started)
        runtime.holds["record"].set()
        later.future.result(5)
