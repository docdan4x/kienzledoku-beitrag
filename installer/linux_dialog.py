"""Guided role selection and field-level validation."""

import uuid
from installer.linux_plan import ACCOUNTS, PORTS, ROLES, INTENTS, require
from installer.linux_package import VERSIONS
from installer.linux_terminal import ask, entry, choose, yes
from installer.linux_overview import LABELS, installed
from installer import linux_profiles as profiles

ACTIONS = dict(
    install="Module installieren oder ergänzen",
    configure="Einstellungen ändern",
    update="Auswahl aktualisieren",
    all="Alle installierten Module aktualisieren",
    check="Funktion prüfen",
    repair="Module reparieren",
    disable="Connect-Freigabe deaktivieren",
    enable="Connect-Freigabe aktivieren",
    remove="Module entfernen",
    models="Modellverwaltung im Commander",
    load="Profil importieren",
)
PRESETS = dict(
    practice="Praxisserver",
    ai="KI-Server",
    workstation="Arbeitsplatz",
    both="Kombinierter Server und Arbeitsplatz",
    individual="Individuelle Auswahl",
    tools="Nur KienzleBench",
)
DEFAULTS = dict(
    practice={"server": list(ACCOUNTS)},
    ai={"server": ["commander"]},
    workstation={"workstation": ["record"]},
    both={"server": list(ACCOUNTS), "workstation": ["record", *ACCOUNTS]},
)
PURPOSE = dict(
    ocr="OCR verarbeitet Dokumente. Prüfen Sie Dienstadresse und Schreibbetrieb.",
    befundwand="Legen Sie fest, wo Befunde erreichbar sind und welche Netze zugreifen dürfen.",
    datenpflege="Die Geräteverwaltung erfolgt in Connect. Richten Sie zuerst den Datenpflege-Server 1.1 ein.",
    sumup="Für Zahlungen benötigen wir Praxisangaben und die Verbindung zum Terminal.",
    commander="Wir wählen KI-Dienste, Grafikkarten und Modelle.",
    record="Wir verbinden die Aufnahme mit dem zuständigen Commander.",
    sms="Das SMS-Fenster läuft lokal. Den Versandweg richten Sie im Anwendungsmenü ein.",
    diktat="Diktat nutzt die Record-Laufzeit in diesem Benutzerkonto.",
    bench="Das Testprogramm wird über den Befehl kienzlebench verfügbar.",
    connect="Connect verwaltet den zentralen T2med-Zugang.",
)


def payment(old=None):
    old = old or {}
    practice = old.get("practice", {})
    opts = {
        "practice": {
            key: entry(label, practice.get(key, ""))
            for key, label in (
                ("name", "Praxisname"),
                ("street", "Straße und Hausnummer"),
                ("city", "PLZ und Ort"),
            )
        }
    }
    saved = old.get("sumup", {})
    while True:
        action = choose(
            "Wie soll SumUp arbeiten?",
            dict(
                mock="Simulation ohne Zahlung und T2med-Eintrag",
                live="Echtes Terminal und T2med verwenden",
                later="SumUp erst später einrichten",
            ),
            2 if saved.get("mode") == "live" else 1,
        )
        if action == "later":
            return None
        if action == "mock":
            opts.update(sumup={"mode": "mock"}, fhir={"mode": "mock"})
            return opts
        account = dict(
            mode="live", app_id=entry("SumUp App-ID", saved.get("app_id", "de.kienzle.sumup"))
        )
        for key, label in (("merchant_code", "Händlercode"), ("reader_id", "Terminal-ID")):
            while True:
                val = ask(label, saved.get(key, ""))
                if val and not any(c.isspace() for c in val):
                    account[key] = val
                    break
                correction = choose(
                    label + " fehlt oder enthält Leerzeichen.",
                    dict(retry="Korrigieren", later="SumUp später einrichten", mock="Simulation"),
                    1,
                )
                if correction == "later":
                    return None
                if correction == "mock":
                    opts.update(sumup={"mode": "mock"}, fhir={"mode": "mock"})
                    return opts
        opts.update(
            sumup=account,
            fhir=dict(mode="live"),
            secretRefs={k: "kd-" + uuid.uuid4().hex for k in ("sumup.api_key", "sumup.affiliate_key")},
        )
        print("Die Schlüssel werden erst nach Bestätigung des SumUp-Plans verdeckt abgefragt.")
        return opts


def select(inventory, action=None, base=None):
    if base is not None:
        return dict(base, intent=action or "install")
    if not action:
        options = ACTIONS.copy()
        if profiles.checkpoint().is_file():
            options = {"resume": "Unterbrochene Einrichtung fortsetzen", **options}
        action = choose("Was möchten Sie tun?", options)
    if action == "resume":
        print(
            "Bestand wird neu geprüft. Zugangsdaten und Zertifikatsfreigaben werden erneut abgefragt."
        )
        return profiles.load(profiles.checkpoint(), True)
    if action == "load":
        return profiles.load(entry("Pfad zur exportierten JSON-Datei"))
    if action == "models":
        return dict(
            server={"commander": {}},
            intent="configure" if "commander.server" in inventory else "install",
        )
    if action == "all":
        groups = installed(inventory)
        require(any(groups.values()), "Keine verwalteten Komponenten für dieses Konto erkannt.")
        return dict(groups, intent="update")
    require(action in INTENTS, "Unbekannte Aktion.")
    filters = action in ("enable", "disable")
    if action == "install":
        preset = choose(
            "Was möchten Sie einrichten?",
            PRESETS,
            help_text="Die Vorschläge lassen sich im nächsten Schritt ändern.",
        )
    else:
        preset = "individual"
    if preset == "individual":
        choices = dict(workstation="Arbeitsplatz", server="Server", both="Arbeitsplatz und Server")
        if not filters:
            choices["tools"] = "Nur KienzleBench"
        where = choose("Welche Rollen möchten Sie bearbeiten?", choices)
    else:
        where = "server" if preset in ("practice", "ai") else preset
    req = dict(intent=action)
    for role in ("server", "workstation"):
        if where not in ("both", role):
            continue
        group = {}
        for name in ROLES[role]:
            if filters and name not in ACCOUNTS and name not in ("sms", "record"):
                continue
            hint = f" · Port {PORTS[name]}" if role == "server" and name in PORTS else ""
            if name + "." + role in inventory or inventory.get(name):
                hint += "  ✓"
            if role == "server" and inventory.get("standalone." + name):
                hint += " · Einzelinstallation"
            group[name] = f"{LABELS[name]} {VERSIONS[name]}{hint}"
        default = ",".join(
            str(list(group).index(name) + 1) for name in DEFAULTS.get(preset, {}).get(role, [])
        )
        selected = choose(
            ("Dienste auf diesem Rechner" if role == "server" else "Funktionen am Arbeitsplatz")
            + "  ·  Minus für keine Auswahl",
            group,
            default,
            multiple=True,
        )
        req[role] = {name: {} for name in selected}
    auto = "commander" in req.get("server", {}) or bool(
        {"record", "diktat"} & req.get("workstation", {}).keys()
    )
    if where == "tools" or (
        not auto and action == "install" and yes("KienzleBench 1.4 zusätzlich installieren?")
    ):
        req["tools"] = dict(bench={})
    require(any(req.get(k) for k in ROLES), "Keine Komponente ausgewählt.")
    return req
