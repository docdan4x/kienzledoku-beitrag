"""Review Connect's TLS diagnostics. Never accept pins from a profile."""

import json
import subprocess
from installer.linux_package import strict
from installer.linux_terminal import choose, yes, section, safe, colour
from installer.linux_plan import require


def preview(binary, settings, revision):
    result = subprocess.run(
        [binary, "--suite-certificates"],
        input=json.dumps({"t2med": settings}).encode(),
        capture_output=True,
        timeout=18,
    )
    require(result.returncode == 0, "Connect konnte die T2med-Einstellungen nicht prüfen.")
    response = strict(result.stdout)
    require(response["revision"] == (revision or ""), "Connect wurde inzwischen geändert. Neu planen.")
    require(
        [r["module"] for r in response["reports"]] == ["t2med", "cdn"],
        "Unvollständige Zertifikatsprüfung.",
    )
    return response


def prompt(response):
    section(
        "T2med · Zertifikatsprüfung",
        "Vergleichen Sie die SHA-256-Fingerabdrücke mit den Angaben der Serveradministration.",
    )
    reports = response["reports"]
    options = {}
    pinnable = []
    changed = False
    for report in reports:
        label = "FHIR" if report["module"] == "t2med" else "CDN"
        print(f"\n  {label} · {safe(report['address'])}")
        if report.get("error"):
            print(colour("  " + safe(report["error"]), 31))
            continue
        for field, title in (
            ("subject", "Inhaber"),
            ("issuer", "Aussteller"),
            ("not_before", "Gültig ab"),
            ("not_after", "Gültig bis"),
            ("sha256", "SHA-256"),
            ("result", "TLS-Prüfung"),
        ):
            print(f"  {title:13} {safe(report[field])}")
        previous = report.get("previous")
        if previous and previous != report["sha256"]:
            changed = True
            print(
                colour("  ACHTUNG · Zertifikat geändert. Bisheriger SHA-256\n  " + safe(previous), 31)
            )
        elif previous and report["allowed"]:
            print(colour("  ✓ Gespeicherter Fingerabdruck bestätigt.", 32))
        if report["can_pin"]:
            pinnable.append(report)
        elif not report["allowed"]:
            print(colour("  Keine Freigabe möglich. Laufzeit und Server prüfen.", 31))
    if len(pinnable) == 2 and pinnable[0]["sha256"] == pinnable[1]["sha256"]:
        options["both"] = "Identische FHIR- und CDN-Zertifikate gemeinsam pinnen"
    if pinnable:
        options["single"] = "Zertifikate einzeln freigeben"
    options.update(
        retry="Erneut prüfen",
        edit="Serveradresse oder CA ändern",
        keep="Bestehende Pins beibehalten, sonst reguläre TLS-Prüfung",
    )
    if not all(r["allowed"] for r in reports):
        print(colour("  Ohne gültige Freigabe bleiben betroffene Verbindungen gesperrt.", 33))
    action = choose(
        "Wie möchten Sie mit den Zertifikaten verfahren?",
        options,
        help_text="Ein Pin gilt für genau einen Host und Port. Er ersetzt keine abgelaufenen Zertifikate.",
    )
    if action in ("retry", "edit"):
        return action
    if action == "keep":
        return []
    chosen = []
    if action == "both":
        if not yes(
            "Beide Fingerabdrücke abgeglichen? "
            + ("Vorhandene Bindung ersetzen?" if changed else "Beide pinnen?")
        ):
            return "retry"
        chosen = pinnable
    else:
        for report in pinnable:
            verb = "Vorhandenen Pin ersetzen" if report.get("previous") else "Zertifikat pinnen"
            if yes(f"{safe(report['address'])} · {verb} nach Abgleich?"):
                chosen.append(report)
    return [
        dict(
            module=r["module"],
            address=r["address"],
            sha256=r["sha256"],
            previous=r.get("previous", ""),
            reviewed=response["reviewed"],
        )
        for r in chosen
    ]
