"""Privileged Linux suite operations. Never run from an unverified module archive."""

import fcntl
from installer import linux_terminal as ui
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import time

from installer.linux_adoption import adoption, renew_sumup
from installer.linux_package import PackageError, invoke, package, read_catalog, sha, strict
from installer.linux_plan import require, ACCOUNTS

ROOT = Path(__file__).resolve().parents[1]
STATE = Path("/var/lib/kienzledoku-installer")
INVENTORY = STATE / "inventory.json"
LAUNCH = Path("/usr/local/bin/kienzledoku-verwalten")
CONNECT = Path("/usr/local/bin/kienzleconnect")
CONFIG = Path("/etc/kienzledoku/kienzledoku.toml")
RELEASES = Path("/opt/kienzledoku-installer/releases")


def ensure_folder(folder, mode=0o755):
    folder.mkdir(exist_ok=True, parents=True, mode=mode)
    for d in [folder, *folder.parents]:
        require(
            not d.is_symlink() and d.stat().st_uid == os.geteuid() and not d.stat().st_mode & 0o022,
            "Ungeschütztes Verzeichnis: " + str(d),
        )


def atomic(path, data, mode=0o600):
    if path.is_symlink():
        raise ValueError("Verknüpfung am Dateiziel.")
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        temp = Path(f.name)
        os.fchmod(f.fileno(), mode)
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    try:
        temp.replace(path)
    finally:
        temp.unlink(missing_ok=True)


def read_inventory():
    return strict(INVENTORY.read_bytes()) if INVENTORY.is_file() else {}


def fingerprint(p):
    require(not p.is_symlink() and (not p.exists() or p.is_file()), "Unerwarteter Dateityp: " + str(p))
    return sha(p.read_bytes()) if p.exists() else None


def tty_confirm(question):
    with open("/dev/tty", "r", encoding="utf-8") as terminal:
        return ui.yes(question, fd=terminal.fileno())


def hidden_value(label):
    with open("/dev/tty", "r", encoding="utf-8") as terminal:
        while True:
            result = ui.read(label, secret=True, fd=terminal.fileno())
            if result.strip():
                return result
            print("Ein Schlüssel ist erforderlich. Strg+C bricht ab.")


def connect(args, request=None):
    cmd = [CONNECT, *args]
    p = subprocess.run(
        cmd, input=json.dumps(request).encode() if request is not None else b"", capture_output=True
    )
    if p.returncode:
        raise ValueError(
            "Connect • "
            + args[0]
            + " fehlgeschlagen. Ziel, Rollen, Zertifikate und Bestandsänderungen prüfen."
        )
    return strict(p.stdout) if request is not None else p.stdout.decode().strip()


def update_roles(changes, t2med=None, pins=None):
    req = {"changes": changes}
    if pins:
        req["pins"] = pins
    if t2med:
        req["t2med"] = t2med
    result = connect(["--suite-plan"], req)
    if result["changes"]:
        print("Connect • " + ", ".join(result["changes"]), flush=True)
        connect(["--suite-apply"], dict(req, revision=result["revision"]))
    connect(["--check"])


def identity(entry):
    return {k: entry[k] for k in ("schema", "id", "role")}


def module_folder(root, entry, directory):
    folder = directory / (entry["id"] + "-" + entry["role"])
    package(root / "modules" / entry["file"], entry, folder)
    return folder


def save_state(path, data):
    atomic(path, json.dumps(data, sort_keys=True, indent=2).encode())


class Transaction:
    def __init__(self, tid, resume=False):
        require(bool(re.fullmatch("kd[0-9a-f]{24}", tid)), "Ungültige Vorgangskennung.")
        self.id = tid
        self.base = STATE / "transactions" / tid
        self.file = self.base / "transaction.json"
        if resume:
            self.data = strict(self.file.read_bytes())
        else:
            ensure_folder(self.base.parent, 0o700)
            self.base.mkdir(mode=0o700)
            self.data = {
                "modules": [],
                "files": {},
                "state": "running",
                "root": str(ROOT),
                "time": int(time.time()),
            }
            self.flush()

    def flush(self):
        save_state(self.file, self.data)

    def watch(self, path):
        if str(path) in self.data["files"]:
            return
        before = fingerprint(path)
        key = "backup-" + str(len(self.data["files"]))
        meta = {"before": before, "after": before, "key": key}
        if before is not None:
            st = path.stat()
            require(
                st.st_uid == os.geteuid() and not st.st_mode & 0o022,
                "Fremder oder ungeschützter Bestand: " + str(path),
            )
            atomic(self.base / key, path.read_bytes())
            meta.update(mode=stat.S_IMODE(st.st_mode), gid=st.st_gid)
        self.data["files"][str(path)] = meta
        self.flush()

    def record(self, path):
        self.data["files"][str(path)]["after"] = fingerprint(path)
        self.flush()

    def write(self, path, content, mode):
        ensure_folder(path.parent)
        self.watch(path)
        require(
            fingerprint(path) == self.data["files"][str(path)]["after"],
            "Zwischenzeitlich geänderte Datei: " + str(path),
        )
        if fingerprint(path) != sha(content):
            atomic(path, content, mode)
            self.record(path)

    def change_connect(self, changes, t2med=None, pins=None):
        ensure_folder(CONFIG.parent)
        self.watch(CONFIG)
        require(
            fingerprint(CONFIG) == self.data["files"][str(CONFIG)]["after"],
            "Connect wurde parallel geändert.",
        )
        update_roles(changes, t2med, pins)
        self.record(CONFIG)

    def rollback(self, root, catalog):
        require(
            self.data["state"] in ("running", "done", "interrupted"),
            "Vorgang wurde bereits zurückgenommen.",
        )
        self.data["state"] = "interrupted"
        self.flush()
        for name, m in self.data["files"].items():
            require(
                fingerprint(Path(name)) == m["after"],
                "Wiederherstellung gestoppt. Datei inzwischen geändert: " + name,
            )
        with tempfile.TemporaryDirectory(dir=STATE) as folder:
            while self.data["modules"]:
                key, mid = self.data["modules"][-1]
                e = catalog[key]
                mod = module_folder(root, e, Path(folder))
                invoke(mod, "rollback", dict(identity(e), transactionId=mid))
                self.data["modules"].pop()
                self.flush()
        for name, m in reversed(list(self.data["files"].items())):
            path = Path(name)
            if m["before"] != m["after"]:
                require(
                    fingerprint(path) == m["after"],
                    "Wiederherstellung wegen paralleler Änderung gestoppt.",
                )
                if m["before"] is None:
                    path.unlink(missing_ok=True)
                else:
                    b = (self.base / m["key"]).read_bytes()
                    require(sha(b) == m["before"], "Sicherung verändert.")
                    atomic(path, b, m["mode"])
                    os.chown(path, -1, m["gid"])
                self.record(path)
        self.data["state"] = "restored"
        self.flush()


def show_changes(name, result):
    print("\n" + name + " • " + result["status"], flush=True)
    for key in (
        "changes",
        "packages",
        "warnings",
        "diskBytes",
        "requiredBytes",
        "services",
        "restartRequired",
        "requiresAdmin",
    ):
        value = result.get(key)
        if not value:
            continue
        if isinstance(value, list):
            value = ", ".join(str(v) for v in value if isinstance(v, str))
        if isinstance(value, (bool, int, str)):
            print("  " + key + " • " + str(value)[:1500], flush=True)


def run_adapter(folder, entry, task, intent, tx):
    ident = identity(entry)
    info = invoke(folder, "detect", ident)
    if intent == "check":
        return invoke(folder, "check", ident)
    if intent == "remove" and info["status"] == "absent":
        return {}
    if intent == "install" and info["status"] == "present" and info.get("managed"):
        # Befundwand 1.6.3 was repackaged without a version change.
        same = info.get("installedVersion") == entry["version"]
        repackaged = entry["id"] == "befundwand" and entry["version"] == "1.6.3"
        intent = "configure" if same and not repackaged else "update"
    intent, settings = adoption(info, entry["id"], intent, task["settings"], tty_confirm)
    req = dict(ident, intent=intent, settings=settings)
    try:
        proposal = invoke(folder, "plan", req)
    except PackageError as exc:
        if (entry["id"] != "sumup" or exc.code != "certificate_mismatch"
                or info["status"] != "present" or intent not in ("update", "repair", "configure")):
            raise
        renew_sumup(settings, tx, tty_confirm)
        proposal = invoke(folder, "plan", req)
    show_changes(task["key"], proposal)
    if proposal["status"] == "unchanged":
        return proposal
    require(proposal["status"] == "ready" and proposal.get("revision"), "Unvollständige Modulplanung.")
    require(tty_confirm("Diesen Modulplan ausführen?"), "Vorgang abgebrochen.")
    mid = tx.id + "-" + entry["id"] + "-" + entry["role"]
    req.update(revision=proposal["revision"], transactionId=mid)
    if entry["id"] == "sumup" and req["settings"].get("secretRefs"):
        req["secrets"] = {
            k: hidden_value("SumUp • " + k + " (verborgen) ") for k in req["settings"]["secretRefs"]
        }
    tx.data["pending"] = [task["key"], mid]
    tx.flush()
    result = invoke(folder, "remove" if intent == "remove" else "apply", req)
    tx.data.pop("pending")
    if result["changed"]:
        tx.data["modules"].append([task["key"], mid])
    tx.flush()
    return proposal


def activate(tx):
    cmd = (
        """#!/bin/sh
# KienzleDoku Linux-Modulverwaltung
if [ "$1" = "--open" ]; then
    if [ -z "$2" ]; then exec /usr/local/bin/kienzleconnect --settings; fi
    case "$2" in
      kienzledoku://*) link="$2"; set --; printf '%s' "$link" | /usr/local/bin/kienzleconnect --deep-link-stdin; exit $? ;;
      *) exit 2 ;;
    esac
fi
exec """
        + str(ROOT / "install_linux.sh")
        + ' "$@"\n'
    ).encode()
    if LAUNCH.exists():
        require(
            LAUNCH.read_bytes().startswith(b"#!/bin/sh\n# KienzleDoku Linux-Modulverwaltung\n"),
            "Fremder Verwaltungsstarter.",
        )
    tx.write(LAUNCH, cmd, 0o755)


def perform(p, tx, inventory, catalog):
    removing = p["intent"] == "remove"
    checking = p["intent"] == "check"
    setup = {}
    if not checking:
        activate(tx)
    if p["connect"]:
        removing_connect = removing and any(
            c["name"] == "connect" and c["role"] == "server" for c in p["components"]
        )
        if removing_connect:
            import tomllib

            require(
                len(p["components"]) == 1
                and not (
                    set(inventory)
                    - {"connect.system", "commander.server", "bench.tools", "diktat.workstation"}
                ),
                "Connect wird noch benötigt. Erst die zugehörigen Komponenten entfernen.",
            )
            if CONFIG.is_file():
                config = tomllib.loads(CONFIG.read_text())
                for module in (*ACCOUNTS, "sms", "record"):
                    section = config.get(module, {})
                    require(
                        not any(
                            settings.get("enabled")
                            for settings in (
                                section,
                                section.get("workstation", {}),
                                section.get("service", {}),
                            )
                        ),
                        "Connect-Freigabe noch aktiv: " + module,
                    )
            require(
                inventory.get("connect.system", {}).get("managed")
                and CONNECT.is_file()
                and fingerprint(CONNECT) == inventory["connect.system"]["sha256"],
                "Fremde Connect-Installation bleibt erhalten.",
            )
            tx.watch(CONNECT)
            CONNECT.unlink()
            tx.record(CONNECT)
            inventory.pop("connect.system")
            tx.write(INVENTORY, json.dumps(inventory, sort_keys=True).encode(), 0o644)
            return
        if p["intent"] in ("install", "configure", "repair", "update") or p.get("pins"):
            owned = inventory.get("connect.system", {}).get("managed", not CONNECT.exists())
            if CONNECT.exists() and fingerprint(CONNECT) != sha((ROOT / "kienzleconnect").read_bytes()):
                previous = inventory.get("connect.system", {}).get("sha256")
                if previous != fingerprint(CONNECT):
                    require(
                        not CONNECT.is_symlink()
                        and CONNECT.is_file()
                        and CONNECT.stat().st_uid == 0
                        and not CONNECT.stat().st_mode & 0o022
                        and CONNECT.read_bytes()[:4] == b"\x7fELF"
                        and b"KienzleDoku Connect" in CONNECT.read_bytes(),
                        "Fremder Connect-Pfad. Keine automatische Übernahme.",
                    )
                    require(
                        tty_confirm("Vorhandenes Connect sichern und durch 2.2.0 ersetzen?"),
                        "Übernahme abgebrochen.",
                    )
            tx.write(CONNECT, (ROOT / "kienzleconnect").read_bytes(), 0o755)
            require(connect(["--version"]).endswith("2.2.0"), "Connect-Version falsch.")
            inventory["connect.system"] = dict(
                version="2.2.0", sha256=fingerprint(CONNECT), managed=owned
            )
        if not checking:
            require(
                CONNECT.is_file() and (not removing or CONFIG.exists()),
                "Zentrales Connect fehlt. Bitte zuerst die Installation prüfen.",
            )
            uid = str(int(os.environ.get("SUDO_UID", os.getuid())))
            early = []
            for r in p["roles"]:
                if r["role"] == "workstation":
                    key = r["module"] + ".workstation"
                    users = set(inventory.get(key, {}).get("users", []))
                    if removing and users - {uid}:
                        require(
                            r["module"] not in ("sms", "befundwand")
                            or not any(t["key"] == key for t in p["actions"]),
                            "Dieses Programm wird von weiteren Benutzerkonten verwendet.",
                        )
                        r["shared"] = True
                    if not removing and r["enabled"]:
                        inventory.setdefault(key, {})["users"] = sorted(users | {uid})
                if not removing or (r["module"] == "sms" and not r.get("shared")):
                    early.append(r)
            if early or not CONFIG.exists() or p["t2med"] or p.get("pins"):
                tx.change_connect(early, p["t2med"], p.get("pins"))
        connect(["--check"])
    with tempfile.TemporaryDirectory(dir=STATE) as temp:
        for task in p["actions"]:
            entry = catalog[task["key"]]
            print(
                "\n" + entry["id"] + " · " + entry["role"] + " · Modulplan und Funktionsprüfung",
                flush=True,
            )
            folder = module_folder(ROOT, entry, Path(temp))
            proposal = run_adapter(folder, entry, task, p["intent"], tx)
            if removing:
                continue
            if task["key"] == "befundwand.workstation" and not checking:
                adapter = proposal.get("connect", {}).get("befundwand", {}).get("adapter")
                if adapter:
                    require(
                        Path(adapter).is_relative_to("/opt/kienzledoku-befundwand-local")
                        and ".." not in Path(adapter).parts,
                        "Unerwarteter Starter der Befundwand.",
                    )
                    tx.change_connect(
                        [
                            dict(
                                module="befundwand",
                                role="workstation",
                                mode="local",
                                enabled=True,
                                url="",
                                ca_file="",
                                adapter=adapter,
                            )
                        ]
                    )
            checked = proposal if checking else invoke(folder, "check", identity(entry))
            setup[task["key"]] = checked.get("setup")
            if task["key"] == "datenpflege.server" and checked.get("setup") == "pending":
                steps = checked.get("pendingSetup", [])
                if "addTabletInConnect" in steps:
                    print("  Connect → Datenpflege → iPad hinzufügen und koppeln.")
                count = sum(str(item).startswith("pair.") for item in steps)
                if count:
                    print(f"  Connect → Datenpflege • Noch zu koppelnde iPads: {count}")
            print(
                task["key"]
                + " • geprüft"
                + (" • Einrichtung offen" if checked.get("setup") == "pending" else ""),
                flush=True,
            )
        if removing:
            late = [r for r in p["roles"] if r["module"] != "sms" and not r.get("shared")]
            if late:
                tx.change_connect(late)
        if p["connect"]:
            for r in p["roles"]:
                if r["enabled"]:
                    connect(["--check-role", r["module"], r["role"]])
    if checking:
        return
    for c in p["components"]:
        name = c["name"]
        if name not in ACCOUNTS and name not in ("sms", "commander", "record", "diktat", "bench"):
            continue
        key = name + "." + c["role"]
        uid = str(int(os.environ.get("SUDO_UID", os.getuid())))
        users = set(inventory.get(key, {}).get("users", []))
        if removing:
            if users - {uid}:
                inventory[key]["users"] = sorted(users - {uid})
            else:
                inventory.pop(key, None)
        elif p["intent"] not in ("enable", "disable"):
            item = inventory.setdefault(key, {})
            if key in setup:
                if setup[key] == "pending":
                    item["setup"] = "pending"
                else:
                    item.pop("setup", None)
            if c["role"] != "server":
                owners = {uid}
                if name == "bench" and p["commander"]:
                    owners = {"0", uid} if p["record"] else {"0"}
                item["users"] = sorted(users | owners)
            if c["via"] != "connect":
                item["version"] = c["version"]
            if name in ("befundwand", "datenpflege") and c["role"] == "server":
                settings = next(
                    (x["settings"] for x in p["actions"] if x["key"] == name + ".server"), {}
                )
                if settings.get("allowedNetworks"):
                    item["allowedNetworks"] = settings["allowedNetworks"]
                elif name == "datenpflege" and settings.get("allowedNetworks") == "":
                    item.pop("allowedNetworks", None)
            if c["address"]:
                item["publicUrl" if c["role"] == "server" else "url"] = c["address"]
            if c["role"] == "workstation":
                item["mode"] = "server" if c["via"] == "connect" else "local"
            for a in p["listeners"]:
                if a["name"] == name:
                    item.update(bind=a["bind"], port=a["port"])
                if name == "befundwand" and a["name"] == name + ".intern":
                    item["listenPort"] = a["port"]
    if removing and (p["commander"] or p["record"]) and "bench.tools" in inventory:
        bench = inventory["bench.tools"]
        owners = set(bench.get("users", []))
        if p["record"]:
            owners.discard(str(int(os.environ.get("SUDO_UID", os.getuid()))))
        if p["commander"]:
            owners.discard("0")
        if owners:
            bench["users"] = sorted(owners)
        else:
            inventory.pop("bench.tools")
    tx.write(INVENTORY, json.dumps(inventory, sort_keys=True).encode(), 0o644)


def main():
    require(
        os.geteuid() == 0
        and ROOT.parent == RELEASES
        and ROOT.name == sha((ROOT / "files.json").read_bytes()),
        "Systemschritt nur aus geprüftem Paket starten.",
    )
    os.umask(0o022)
    ensure_folder(STATE)
    catalog = read_catalog(ROOT)
    msg = strict(sys.stdin.buffer.read(1024 * 1024))
    with (STATE / "suite.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError("Eine andere Installation läuft bereits.") from None
        pending = STATE / "pending"
        if "rollback" in msg:
            tx = Transaction(msg["rollback"], True)
            require(
                not pending.exists() or pending.read_text() == tx.id,
                "Anderen unterbrochenen Vorgang zuerst prüfen.",
            )
            require(
                tx.data["root"] == str(ROOT),
                "Für Rücknahme das passende ursprüngliche Paket verwenden.",
            )
            tx.rollback(ROOT, catalog)
            pending.unlink(missing_ok=True)
            print("Systemschritte wiederhergestellt • " + tx.id)
            return
        if pending.exists():
            raise ValueError("Unterbrochene Installation zuerst prüfen • " + pending.read_text())
        inventory = read_inventory()
        p = msg["plan"]
        if p["connect"]:
            require(
                fingerprint(CONFIG) == msg.get("configHash"),
                "Connect wurde inzwischen geändert. Bitte neu planen.",
            )
        require(
            msg["inventoryHash"] == sha(json.dumps(inventory, sort_keys=True).encode()),
            "Bestand geändert. Bitte neu planen.",
        )
        if p["intent"] == "check":
            perform(p, None, inventory, catalog)
            return
        tx = Transaction(msg["id"])
        atomic(pending, tx.id.encode())
        print("Wiederherstellungspunkt • " + tx.id, flush=True)
        try:
            perform(p, tx, inventory, catalog)
            tx.data["state"] = "done"
            tx.flush()
        except BaseException as exc:
            if isinstance(exc, ValueError):
                print("Ursache • " + str(exc), file=sys.stderr, flush=True)
            print("Installation unterbrochen • Änderungen werden zurückgenommen.", file=sys.stderr)
            tx.rollback(ROOT, catalog)
            print("Bestätigte Schritte zurückgenommen • " + tx.id, file=sys.stderr)
            if "pending" in tx.data:
                print("Letzten Modulstatus prüfen • " + tx.data["pending"][1], file=sys.stderr)
            pending.unlink()
            raise
        pending.unlink()
