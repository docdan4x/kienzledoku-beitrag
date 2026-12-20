"""Desktop registration and per-account recovery. No system configuration writes."""

import json
import os
from pathlib import Path
import shutil
import subprocess
from installer.linux_plan import require, SMS
from installer.linux_system import atomic, fingerprint, CONNECT, LAUNCH
from installer.linux_package import sha, strict

SCHEME = "x-scheme-handler/kienzledoku"
HANDLER = "kienzledoku-connect.desktop"
TAG = "X-KienzleDoku-Managed=2.0"


def data_home():
    data = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local/share")
    require(data.is_absolute(), "XDG_DATA_HOME muss absolut sein.")
    return data


def state():
    path = (
        Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "kienzledoku-installer"
    )
    require(path.is_absolute() and not path.is_symlink(), "Unsicherer Benutzerpfad.")
    return path


def association():
    return subprocess.check_output(["xdg-mime", "query", "default", SCHEME], text=True).strip()


def switch(handler):
    subprocess.run(["xdg-mime", "default", handler, SCHEME], check=True)
    require(association() == handler, "Desktop hat die neue Protokollzuordnung abgelehnt.")


def desktop(title, command, icon, protocol=False, terminal=False):
    return (
        "[Desktop Entry]\nType=Application\n"
        + TAG
        + "\nName="
        + title
        + "\nExec="
        + command
        + "\nIcon="
        + icon
        + "\nTerminal="
        + str(terminal).lower()
        + "\nCategories=Office;\n"
        + ("MimeType=" + SCHEME + ";\n" if protocol else "")
    ).encode()


def desktop_paths():
    home = data_home()
    apps = home / "applications"
    return dict(
        handler=apps / HANDLER,
        manager=apps / "kienzledoku-verwalten.desktop",
        icon=home / "icons/hicolor/scalable/apps/kienzledoku-connect.svg",
        sms=apps / "kienzledoku-sms.desktop",
        record=apps / "kienzledoku.desktop",
        starter=Path.home() / ".local/bin/kienzledoku",
    )


def journal(tid, record=False):
    from kienzledoku_config import config_dir

    folder = state() / tid
    folder.mkdir(mode=0o700, parents=True, exist_ok=False)
    files = desktop_paths()
    if record:
        for name in ("config.toml", "installer.json", "commander.token"):
            files[name] = config_dir() / name
    else:
        files.pop("record")
        files.pop("starter")
    saved = {"previous": association(), "files": {}}
    for key, p in files.items():
        before = fingerprint(p)
        if before is not None:
            if key in ("handler", "manager", "sms"):
                require(TAG in p.read_text(), "Fremder Menüeintrag: " + str(p))
            atomic(folder / key, p.read_bytes())
        saved["files"][key] = {
            "file": str(p),
            "before": before,
            "mode": p.stat().st_mode & 0o777 if p.exists() else 0o600,
        }
    atomic(folder / "desktop.json", json.dumps(saved).encode())
    return folder


def finish(folder):
    saved = strict((folder / "desktop.json").read_bytes())
    for item in saved["files"].values():
        item["after"] = fingerprint(Path(item["file"]))
    atomic(folder / "desktop.json", json.dumps(saved).encode())


def restore(folder, immediate=False):
    saved = strict((folder / "desktop.json").read_bytes())
    if not immediate:
        for item in saved["files"].values():
            require(
                fingerprint(Path(item["file"])) == item["after"],
                "Lokale Änderungen nach Installation. Rücknahme angehalten.",
            )
    current = association()
    old = saved["previous"]
    for key, item in saved["files"].items():
        p = Path(item["file"])
        if item["before"] is None:
            if p.exists():
                p.unlink()
        else:
            p.parent.mkdir(parents=True, exist_ok=True)
            data = (folder / key).read_bytes()
            require(sha(data) == item["before"], "Desktop-Sicherung beschädigt.")
            atomic(p, data, item["mode"])
    refresh()
    if current == HANDLER and old and old != HANDLER and valid_handler(old):
        switch(old)
    elif current == HANDLER and not old:
        drop_association()


def valid_handler(name):
    if Path(name).name != name or not name.endswith(".desktop"):
        return False
    return any(
        (base / "applications" / name).is_file()
        for base in (data_home(), Path("/usr/share"), Path("/usr/local/share"))
    )


def drop_association():
    for path in (
        Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config") / "mimeapps.list",
        data_home() / "applications/mimeapps.list",
    ):
        if not path.is_file() or path.is_symlink():
            continue
        output = []
        for line in path.read_text().splitlines(keepends=True):
            k, sep, v = line.partition("=")
            if sep and k.strip() == SCHEME and HANDLER in v.strip().split(";"):
                entries = [x for x in v.strip().split(";") if x and x != HANDLER]
                if entries:
                    output.append(k + "=" + ";".join(entries) + ";\n")
            else:
                output.append(line)
        atomic(path, "".join(output).encode())


def refresh():
    if shutil.which("update-desktop-database"):
        subprocess.run(["update-desktop-database", data_home() / "applications"], check=True)


def register(root, p, old):
    files = desktop_paths()
    selected = {c["name"] for c in p["components"] if c["role"] == "workstation"}
    remove = p["intent"] == "remove"
    if remove:
        if "sms" in selected and files["sms"].is_file() and TAG in files["sms"].read_text():
            files["sms"].unlink()
        if "connect" in selected and files["handler"].is_file():
            require(TAG in files["handler"].read_text(), "Fremde Desktop-Zuordnung bleibt erhalten.")
            current = association()
            prev = state() / "previous-handler"
            saved = prev.read_text() if prev.is_file() else ""
            if current == HANDLER:
                if valid_handler(saved):
                    switch(saved)
                else:
                    drop_association()
            files["handler"].unlink()
        if "connect" in selected:
            manager, icon = files["manager"], files["icon"]
            if manager.is_file() and TAG in manager.read_text():
                manager.unlink()
            if icon.is_file() and icon.read_bytes() == (root / "assets/kienzledoku-connect.svg").read_bytes():
                icon.unlink()
        refresh()
        return
    if not p["connect"]:
        return
    updates = {
        "handler": desktop(
            "KienzleDoku Connect", str(LAUNCH) + " --open %u", "kienzledoku-connect", True
        ),
        "manager": desktop(
            "KienzleDoku · Module verwalten", str(LAUNCH), "kienzledoku-connect", terminal=True
        ),
        "icon": (root / "assets/kienzledoku-connect.svg").read_bytes(),
    }
    if "sms" in selected:
        updates["sms"] = desktop("KienzleDoku SMS", SMS + " --settings", "kienzledoku-connect")
    for key, content in updates.items():
        dest = files[key]
        dest.parent.mkdir(parents=True, exist_ok=True)
        if dest.exists() and key == "icon" and dest.read_bytes() != content:
            raise ValueError("Fremdes Symbol am Connect-Ziel.")
        atomic(dest, content, 0o644)
        if dest.suffix == ".desktop":
            subprocess.run(["desktop-file-validate", dest], check=True)
    refresh()
    subprocess.run([CONNECT, "--check"], check=True)
    if old != HANDLER:
        atomic(state() / "previous-handler", old.encode())
    if association() != HANDLER:
        switch(HANDLER)


def dictation_remove(src):
    home = data_home()
    version = (src / "VERSION").read_text().strip()
    dest = home / "kienzledoku-diktat" / version
    files = [f for f in src.rglob("*") if f.is_file() and f.name != "installieren"]
    for f in files:
        p = dest / f.relative_to(src)
        if p.exists():
            require(fingerprint(p) == sha(f.read_bytes()), "Lokale Diktat-Änderungen bleiben erhalten.")
    for link, target in [
        (Path.home() / ".local/bin/kienzledoku-diktat", dest / "kienzledoku-diktat"),
        (
            home / "icons/hicolor/1024x1024/apps/kienzledoku-diktat.png",
            dest / "icons/kienzledoku-diktat.png",
        ),
        (
            home / "icons/hicolor/scalable/apps/kienzledoku-diktat-recording.svg",
            dest / "icons/kienzledoku-diktat-recording.svg",
        ),
    ]:
        if link.is_symlink() and link.resolve() == target:
            link.unlink()
    desktop_file = home / "applications/de.kienzledoku.Diktat.desktop"
    if desktop_file.is_file() and "X-KienzleDoku-Version=" + version in desktop_file.read_text():
        desktop_file.unlink()
    for f in files:
        (dest / f.relative_to(src)).unlink(missing_ok=True)
    for d in (dest / "icons", dest):
        if d.is_dir() and not any(d.iterdir()):
            d.rmdir()


def record_backup(tid):
    data = data_home() / "kienzledoku"
    folder = data.parent / (".kienzledoku-suite-" + tid)
    if not folder.exists():
        return None
    require(
        not folder.is_symlink()
        and (folder / "transaction.json").is_file()
        and strict((folder / "transaction.json").read_bytes()) == {"schema": 1, "target": str(data)}
        and not (folder / "previous").is_symlink()
        and {i.name for i in folder.iterdir()} <= {"previous", "transaction.json"},
        "Unbekannter Sicherungsordner. Record-Verzeichnis prüfen.",
    )
    return folder


def commit_record(tid):
    folder = record_backup(tid)
    if folder:
        # Keep the original program tree for the last migration. It may contain a full venv.
        print("Record-Sicherung • " + str(folder))


def revert_record(tid):
    folder = record_backup(tid)
    if not folder:
        return
    data = data_home() / "kienzledoku"
    if data.is_dir() and not data.is_symlink() and (data / "kienzledoku.py").is_file():
        data.rename(folder / "incomplete")
    if (folder / "previous").exists():
        (folder / "previous").rename(data)
