"""One editable plan for the terminal. Nothing is installed while editing."""

import time
import tomllib
from urllib.parse import urlsplit

from installer import linux_certificates as tls, linux_network as net, linux_profiles as profiles
from installer.linux_terminal import Back, Cancel, ask, choose, colour, entry, safe, section, yes
from installer.linux_dialog import LABELS, PURPOSE, payment
from installer.linux_overview import active_ports
from installer.linux_plan import ACCOUNTS, PORTS, plan, preflight_ports, require, url
from installer.linux_system import CONFIG, ROOT

EDIT = ("install", "configure", "update", "repair")


def communicate(label, old):
    def validate(value):
        if "://" not in value:
            value = "http://" + value
        u = urlsplit(value)
        require(
            u.hostname
            and not u.username
            and u.password is None
            and not u.query
            and not u.fragment
            and u.path in ("", "/")
            and u.scheme in ("http", "https")
            and u.port != 0
            and not any(c.isspace() for c in value),
            "Bitte IP oder Commander-URL angeben.",
        )
        return value.rstrip("/") + ("" if u.port else ":8185")

    return entry(label, old, validate)


def network_selection(interfaces, current=""):
    if len(interfaces) > 1:
        choices = {
            str(i): f"{n['interface']} · {n['ip']} · {n['network']}"
            for i, n in enumerate(interfaces, 1)
        }
        preferred = next((i for i, n in enumerate(interfaces, 1) if n["ip"] == current), 1)
        k = choose("Welche Netzwerkkarte verbindet diesen Rechner mit der Praxis?", choices, preferred)
        current = interfaces[int(k) - 1]["ip"]
    proposed = current or (interfaces[0]["ip"] if interfaces else "")
    ip = entry(
        "Lokale Server-IP", proposed, net.ipv4, "Adresse des Rechners, auf dem diese Dienste laufen."
    )
    prefix = next((n["network"] for n in interfaces if n["ip"] == ip), "")
    return ip, prefix


class Wizard:
    def __init__(self, req, inv, legacy, revision, from_file=False):
        self.req = req
        self.inv = inv
        self.legacy = legacy
        self.revision = revision
        self.from_file = from_file
        self.intent = req.get("intent", "install")
        self.edit = self.intent in EDIT
        self.servers = req.setdefault("server", {})
        self.desk = req.setdefault("workstation", {})
        self.tools = req.setdefault("tools", {})
        self.interfaces = net.detect()
        self.ip = self.cidr = self.remote = ""
        self.advanced = False
        self.ai = None
        self.record = None
        self.pins = None
        self.deferred = []
        self.completed = set()
        self.old = tomllib.loads(CONFIG.read_text()).get("t2med", {}) if CONFIG.is_file() else {}
        self.initial = {}
        if (
            "record" in self.desk or "diktat" in self.desk
        ) and legacy.client_config.config_path().is_file():
            self.initial = legacy.client_config.load()["connection"]
        self.steps = []
        if self.edit and set(self.servers) & set(ACCOUNTS):
            self.steps.append(("network", "Netzwerk"))
        if self.edit and (
            set(self.desk) - {"diktat"}
            or set(self.servers) - {"commander"}
            or ("diktat" in self.desk and not inv.get("record"))
        ):
            self.steps.append(("t2med", "T2med"))
        for role, group in (
            ("server", self.servers),
            ("workstation", self.desk),
            ("tools", self.tools),
        ):
            for name in group:
                label = (
                    LABELS[name]
                    + {"server": " · Server", "workstation": " · Arbeitsplatz", "tools": ""}[role]
                )
                self.steps.append(((role, name), label))

    def network(self):
        print("  Empfehlung • Server per IP ansprechen und die IP fest vergeben oder im Router reservieren.")
        old_ip = self.ip
        self.ip, prefix = network_selection(self.interfaces, self.ip)
        if prefix:
            print("  Zugehöriges Netz · " + prefix)
        if "befundwand" in self.servers:
            known = self.inv.get("befundwand.server", {})
            candidate = (
                self.cidr
                if old_ip == self.ip and self.cidr
                else self.servers["befundwand"].get("allowedNetworks") or known.get("allowedNetworks")
            )
            if old_ip and self.ip != old_ip:
                candidate = ""
            if prefix:
                try:
                    prefix = net.networks(prefix)
                except ValueError:
                    prefix = ""
            if self.intent == "install" or candidate or not known:
                self.cidr = entry(
                    "Erlaubte Praxisnetze für die Befundwand",
                    candidate or prefix,
                    net.networks,
                    "Nur freigegebene private Netze in CIDR-Schreibweise. Mehrere mit Komma trennen.",
                )
                print("  Freigabe · " + self.cidr)
        self.advanced = (
            choose(
                "Wie möchten Sie die Dienste einrichten?",
                dict(
                    normal="Empfohlen · Standardports und vorhandene Einstellungen",
                    advanced="Erweitert · Einzeladressen, Bindung und interne Ports",
                ),
                2 if self.advanced else 1,
            )
            == "advanced"
        )
        for name, opts in self.servers.items():
            if name not in ACCOUNTS:
                continue
            prev = self.inv.get(name + ".server", {})
            old_url = opts.get("publicUrl") or prev.get("publicUrl")
            if (
                not old_url
                or old_ip
                and urlsplit(old_url).hostname == old_ip
                or (not old_ip and not self.from_file and not prev and name + ".server" not in self.inv)
            ):
                if not prev or self.intent == "install" or old_ip:
                    new_url = url(
                        self.ip
                        + ":"
                        + str((urlsplit(old_url).port if old_url else None) or self.inv.get("legacyPort." + name) or PORTS[name]),
                        name,
                    )
                    if (
                        self.desk.get(name, {}).get("url") == old_url
                        and name in self.desk
                        and self.desk[name].get("mode") != "local"
                    ):
                        self.desk[name]["url"] = new_url
                    opts["publicUrl"] = new_url
            elif self.intent == "install":
                opts.setdefault("publicUrl", old_url)
            if name == "befundwand":
                if self.cidr:
                    opts["allowedNetworks"] = self.cidr
                if old_ip and opts.get("bindAddress") == old_ip:
                    opts["bindAddress"] = self.ip
                elif self.intent == "install" and not self.from_file:
                    opts["bindAddress"] = prev.get("bind") or self.ip
            if old_ip and opts.get("bindAddress") == old_ip:
                opts["bindAddress"] = self.ip
            if old_ip and opts.get("listenAddress") == old_ip:
                opts["listenAddress"] = self.ip

    def connection(self, force=False):
        prior = self.req.get("t2med") or self.old or self.initial
        if not force and prior:
            print("  Vorhandenes T2med-Ziel · " + safe(prior.get("target", "")))
            if not yes("Verbindung ändern?"):
                if self.old and self.intent == "configure" and "connect" in self.desk:
                    self.req["t2med"] = {"target": prior["target"]}
                return
        target = entry(
            "T2med-Server · IP, Name oder FHIR-Adresse",
            prior.get("target", ""),
            net.t2med_url,
            "Geben Sie die Adresse des T2med-Servers ein. Standardport 16567 und FHIR-Pfad werden ergänzt.",
        )
        settings = dict(self.req.get("t2med", {}), target=target, cdn_port=prior.get("cdn_port", 16570))
        if self.advanced or force or yes("CDN-Port oder CA-Datei anpassen?"):
            settings["cdn_port"] = entry("T2med-CDN-Port", settings["cdn_port"], net.port)
            ca = ask("CA-Datei · Minus entfernt den Pfad", prior.get("ca_file", ""))
            settings["ca_file"] = "" if ca == "-" else ca
        self.req["t2med"] = settings
        self.pins = None

    def certificate_review(self, p):
        if not p["connect"] or self.intent not in (*EDIT, "enable", "check"):
            return
        while self.pins is None:
            data = tls.preview(ROOT / "kienzleconnect", p["t2med"], self.revision)
            if self.intent == "check":
                for r in data["reports"]:
                    print(
                        "  "
                        + safe(r["address"])
                        + " · "
                        + ("TLS bestätigt" if r["allowed"] else "Zertifikat prüfen")
                    )
                self.pins = []
                return
            result = tls.prompt(data)
            if result == "retry":
                continue
            if result == "edit":
                if not self.edit:
                    print("Die Serveradresse kann über Einstellungen geändert werden.")
                    continue
                self.connection(True)
                return False
            self.pins = result
        return True

    def server(self, name, opts, force):
        prev = self.inv.get(name + ".server", {})
        if name == "connect":
            return
        manual = force or self.advanced
        if name == "commander":
            if manual or self.intent == "configure" and not self.from_file:

                def commander_port(value):
                    port = net.port(value)
                    require(port >= 1024, "Bitte einen Port ab 1024 wählen.")
                    return port

                opts["port"] = entry(
                    "Commander-Port", opts.get("port", prev.get("port", 8185)), commander_port
                )
            if not self.ai or force:
                self.ai = (
                    self.legacy.server_answers(self.ai[0]) if self.ai else self.legacy.server_answers()
                )
            return
        address = opts.get("publicUrl") or prev.get("publicUrl") or ""
        if manual or not address and not prev or (
            not self.from_file and self.inv.get("standalone." + name)
            and not self.inv.get("legacyPort." + name)
        ):
            new = entry(
                LABELS[name] + " · IP oder HTTPS-Adresse",
                address or self.ip,
                lambda value: url(value, name),
            )
            if address and name in self.desk and self.desk[name].get("url") == address:
                self.desk[name]["url"] = new
            opts["publicUrl"] = address = new
        print("  " + (safe(address) or "Vorhandene Dienstadresse beibehalten"))
        if manual and name != "sumup":
            bind = "listenAddress" if name == "datenpflege" else "bindAddress"
            old = opts.get(bind) or prev.get("bind") or (self.ip if name == "befundwand" else "0.0.0.0")
            opts[bind] = entry(
                "Lokale IPv4-Bindung",
                old,
                lambda v: v if v == "0.0.0.0" and name != "befundwand" else net.ipv4(v),
            )
        if name == "befundwand" and manual:
            opts["allowedNetworks"] = entry(
                "Freigegebene Praxisnetze", opts.get("allowedNetworks", self.cidr), net.networks
            )
            opts["listenPort"] = entry(
                "Interner Anschluss", opts.get("listenPort", prev.get("listenPort", 18765)), net.port
            )
        if name == "ocr" and manual:
            if not prev or yes("OCR-Betriebsart ändern?"):
                opts["writeEnabled"] = yes(
                    "Schreibbetrieb mit Einzelbestätigung?", opts.get("writeEnabled", True)
                )
        if name == "sumup" and self.inv.get("standalone.sumup") and not force and not opts.get("practice"):
            print("  Bestehende SumUp-Einstellungen werden bei bestätigter Übernahme beibehalten.")
            return
        if name == "sumup" and (
            force
            or not self.from_file
            and (not prev or "practice" in opts)
            or (self.intent == "configure" and yes("SumUp-Zugang ändern?"))
        ):
            values = payment(opts)
            if values is None:
                if set(self.servers) == {"sumup"} and not self.desk and not self.tools:
                    print("SumUp wird später eingerichtet.")
                    raise Cancel()
                self.servers.pop(name)
                self.deferred.append("SumUp · Servereinrichtung zurückgestellt")
                return
            opts.pop("secretRefs", None)
            opts.update(values)
        if name == "datenpflege":
            access = opts.get("allowedNetworks", prev.get("allowedNetworks", ""))
            print("  Ohne IP-Beschränkung kann jeder Rechner mit Zugriff auf Datenpflege")
            print("  ohne PIN iPads für die ganze Praxis hinzufügen und löschen.")
            if access:
                print("  Bisherige IP-Beschränkung · " + safe(access))
            if yes("iPad-Verwaltung auf bestimmte IPs oder Netze beschränken?", bool(access)):
                opts["allowedNetworks"] = entry(
                    "Zugelassene IPs oder Netze für die iPad-Verwaltung",
                    access,
                    net.networks,
                    "Mit Komma trennen, z. B. 10.1.1.5,10.1.2.0/24. Der Server selbst bleibt zugelassen.",
                )
            else:
                opts["allowedNetworks"] = ""

    def workstation(self, name, opts, force):
        prev = self.inv.get(name + ".workstation", {})
        if name == "record" and "commander" not in self.servers:
            cfg = self.legacy.client_config.load()
            address = communicate(
                "Commander-Adresse", self.record[0] if self.record else cfg["commander"]["url"]
            )
            token = self.legacy.secret_input("Commander-Token · leer behält den bisherigen Wert › ")
            self.record = (address, token)
        if name not in ACCOUNTS:
            return
        if name == "datenpflege":
            print("  Datenpflege 1.1 verwendet in der Regel Port 8444. Die bisherige Adresse bei Bedarf anpassen.")
        if not force and (self.from_file or self.intent in ("update", "repair") and name != "datenpflege"):
            return
        if name == "befundwand" and yes(
            "Befundwand lokal ohne Server ausführen?", opts.get("mode", prev.get("mode")) == "local"
        ):
            opts.clear()
            opts.update(mode="local")
            return
        value = (
            opts.get("url")
            or prev.get("url")
            or self.servers.get(name, {}).get("publicUrl")
            or self.remote
        )
        opts["url"] = entry(LABELS[name] + " · zuständiger Server", value, lambda v: url(v, name))
        self.remote = urlsplit(opts["url"]).hostname
        opts["mode"] = "server"

    def step(self, index, force=False):
        key, title = self.steps[index]
        progress = f"Schritt {index + 1} von {len(self.steps)}"
        if key == "network":
            section(
                title,
                "Wir legen die gemeinsame Serveradresse und die Freigabe für das Praxisnetz fest.",
                progress,
            )
            self.network()
        elif key == "t2med":
            section(
                "Wir richten jetzt T2med ein.",
                "Connect stellt die Verbindung für alle ausgewählten Fachmodule her.",
                progress,
            )
            self.connection(force)
        else:
            role, name = key
            if name not in self.req[role]:
                return
            section("Wir richten jetzt " + LABELS[name] + " ein.", PURPOSE[name], progress)
            opts = self.req[role][name]
            if role == "server":
                self.server(name, opts, force)
            elif role == "workstation":
                self.workstation(name, opts, force)
        self.completed.add(key)

    def review(self, describe, prepare):
        i = 0
        while self.edit and i < len(self.steps):
            try:
                self.step(i)
                i += 1
            except Back:
                if not i:
                    raise
                i -= 1
        while True:
            try:
                p = plan(self.req, self.inv)
                prepare(self.req, p, self.legacy, True)
                if self.ai:
                    self.ai[0]["CommanderPort"] = self.servers["commander"].get(
                        "port", self.inv.get("commander.server", {}).get("port", 8185)
                    )
                preflight_ports(p, self.inv, active_ports(), self.ai[0] if self.ai else None)
                if self.certificate_review(p) is False:
                    continue
                describe(p, self.inv)
                if not self.edit:
                    return p
                options = {}
                for j, (key, title) in enumerate(self.steps):
                    if key == "network":
                        title += f" · {self.ip} {self.cidr}"
                    elif key == "t2med":
                        title += " · " + safe(
                            (self.req.get("t2med") or self.old or self.initial).get("target", "")
                        )
                    elif key[1] not in self.req[key[0]]:
                        continue
                    options[str(j + 1)] = title
                if p["connect"]:
                    options["tls"] = "Zertifikate erneut prüfen"
                options["export"] = "Einstellungen als Profil exportieren"
                for line in self.deferred:
                    print(colour("  " + line, 33))
                choice = choose(
                    "Plan bearbeiten · Enter bestätigt die Auswahl und startet die Einrichtung",
                    options,
                    enter="apply",
                    help_text="Mit der Nummer öffnen Sie direkt den Abschnitt. 0 bricht vor Änderungen ab.",
                )
                if choice == "apply":
                    if any(time.time() - v["reviewed"] > 270 for v in self.pins or []):
                        print("Zertifikatsprüfung bitte erneuern.")
                        self.pins = None
                        continue
                    return p
                if choice == "export":
                    path = entry(
                        "Neue Profildatei · ohne Geheimnisse, Zertifikate oder Gerätekennungen",
                        "kienzledoku-profil.json",
                    )
                    try:
                        profiles.write_profile(path, self.req)
                        print("Profil gespeichert · " + safe(path))
                    except OSError as exc:
                        print("Profil konnte nicht gespeichert werden · " + safe(exc))
                    continue
                if choice == "tls":
                    self.pins = None
                    continue
                j = int(choice) - 1
                try:
                    self.step(j, True)
                except Back:
                    continue
            except Back:
                if not self.steps or not self.edit:
                    raise
                try:
                    self.step(len(self.steps) - 1, True)
                except Back:
                    raise
            except ValueError as exc:
                if not self.edit or not self.steps:
                    raise
                print(colour(str(exc), 31))
                choice = choose(
                    "Welchen Abschnitt möchten Sie korrigieren?",
                    {str(j + 1): title for j, (_, title) in enumerate(self.steps)},
                )
                self.step(int(choice) - 1, True)
