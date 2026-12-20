"""Portable, allow-listed preferences and per-account installation recovery."""

import json
import os
from pathlib import Path

from installer.linux_desktop import state
from installer.linux_package import strict
from installer.linux_plan import ROLES, INTENTS, require, url
from installer.linux_system import atomic
from installer.linux_network import t2med_url, port


def checkpoint():
    return state() / "linux-2.1-pending.json"


def clean_request(req, local=False):
    # No generic dictionaries in portable profiles. In particular do not persist
    # credentials, auth prompts, paths to credentials, pins or deletion requests.
    intent = req.get("intent", "install") if local else "install"
    require(intent in INTENTS[:4], "Nur Einrichtungsvorgänge können fortgesetzt werden.")
    result = dict(schema=1, intent=intent)
    for role, names in ROLES.items():
        group = req.get(role, {})
        require(isinstance(group, dict) and set(group).issubset(names), "Unbekannte Auswahl im Profil.")
        result[role] = {}
        for name, old in group.items():
            require(isinstance(old, dict), "Ungültige Moduloptionen im Profil.")
            dest = {}
            if name in ("ocr", "sumup", "befundwand", "datenpflege"):
                field = "publicUrl" if role == "server" else "url"
                if old.get(field):
                    dest[field] = url(old[field], name)
                if old.get("mode") in ("local", "server") and role == "workstation":
                    dest["mode"] = old["mode"]
                if name == "ocr" and type(old.get("writeEnabled")) is bool:
                    dest["writeEnabled"] = old["writeEnabled"]
                if name == "befundwand" and role == "server" and "listenPort" in old:
                    dest["listenPort"] = port(str(old["listenPort"]))
            if name == "commander" and "port" in old:
                dest["port"] = port(str(old["port"]))
            if local:
                for k in (
                    "bindAddress",
                    "listenAddress",
                    "allowedNetworks",
                ):
                    if isinstance(old.get(k), str):
                        dest[k] = old[k]

                if name == "sumup" and role == "server" and "practice" in old:
                    dest["practice"] = {
                        k: old["practice"][k]
                        for k in ("name", "street", "city")
                        if isinstance(old["practice"].get(k), str)
                    }
                    dest["sumup"] = {
                        k: v
                        for k, v in old.get("sumup", {}).items()
                        if k in ("app_id", "merchant_code", "reader_id", "mode") and isinstance(v, str)
                    }
            result[role][name] = dest
    if req.get("t2med", {}).get("target"):
        info = req["t2med"]
        result["t2med"] = dict(
            target=t2med_url(info["target"]), cdn_port=port(str(info.get("cdn_port", 16570)))
        )
    return result


def write_profile(path, req):
    data = {"format": "kienzledoku-linux-2.1", "selection": clean_request(req)}
    with open(
        Path(path).expanduser(), "x", encoding="utf-8", opener=lambda n, f: os.open(n, f, 0o600)
    ) as stream:
        json.dump(data, stream, indent=2, ensure_ascii=False)


def save_pending(req, tid):
    path = checkpoint()
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    require(
        not path.is_symlink() and path.parent.stat().st_uid == os.geteuid(), "Unsicherer Ablageort."
    )
    atomic(
        path,
        json.dumps(dict(format="local-2.1", id=tid, selection=clean_request(req, True))).encode(),
        0o600,
    )


def load(path, local=False):
    path = Path(path).expanduser()
    require(
        not path.is_symlink() and path.is_file() and path.stat().st_size <= 262144,
        "Ungültige Profildatei.",
    )
    if local:
        require(
            path.stat().st_uid == os.geteuid() and not path.stat().st_mode & 0o077,
            "Ungeschützter Zwischenstand.",
        )
    try:
        data = strict(path.read_bytes())
        require(
            data["format"] == ("local-2.1" if local else "kienzledoku-linux-2.1"),
            "Unbekanntes Profilformat.",
        )
        request = clean_request(data["selection"], local)
        require(request == data["selection"], "Das Profil enthält unzulässige oder unbekannte Felder.")
        return request
    except (AttributeError, TypeError, KeyError, IndexError):
        raise ValueError("Unvollständiges Profil. Bitte neu exportieren.") from None


def clear_pending(tid):
    path = checkpoint()
    if path.is_file() and not path.is_symlink() and strict(path.read_bytes()).get("id") == tid:
        path.unlink()
