# Datenpflege 1.1 mit Connect 2.2

[Bedienung und Kopplung](installation.md#datenpflege-einrichten-oder-aktualisieren) · [Rollen](connect-2.0.md#rollen-auswählen)

## Umstieg

Zuerst den Datenpflege-Server auf Version 1.1 aktualisieren. Connect 2.2 verwendet die gemeinsame Geräteliste. Bei älteren Servern scheitert der Listenabruf. Ein Rückfall auf das Verfahren mit Arbeitsplatzschlüssel findet nicht statt. Vorhandene Schlüsseldateien bleiben unverändert. Die Rolle des lokalen Linux-Dienstes und das Protokoll über die Standardeingabe bleiben erhalten.

Das Protokoll verwendet **keine eigene Anmeldung für die Geräteverwaltung**. Der Header kennzeichnet die Schnittstelle. Wer die Verwaltungsendpunkte im Netz erreichen kann, kann Anfragen selbst senden und Geräte hinzufügen oder entfernen. Im Linux-Installer lässt sich der Zugriff auf `/devices.php` und `/pairing.php` auf bestimmte IPs oder Netze beschränken. Bei einer Neueinrichtung ist diese Option ausgeschaltet. Die Bestätigung in Connect schützt vor versehentlichem Löschen in dieser Oberfläche.

## Arbeitsplatz

Ein aktivierter Arbeitsplatz benötigt nur die geprüfte HTTPS-Adresse, bei Bedarf eine CA-Datei oder eine geprüfte Zertifikatsbindung. Beispiel für den betreffenden Abschnitt der systemweiten `kienzledoku.toml` mit Schema 2

```toml
[datenpflege.workstation]
enabled = true
mode = "server"
url = "https://datenpflege.praxis.example:8444"
ca_file = ""
adapter = ""
```

Unter `[datenpflege.settings]` steht nach einer neuen lokalen Standardwahl `default_tablet` mit der stabilen Gerätekennung. Die zentrale Liste wird nicht in die TOML kopiert. Frühere Einträge `devices` und `default_device` bleiben nutzbar. Die alte Einstellung `workstation` wird weder benötigt noch übertragen. Für einen Rollenplan genügen `module = "datenpflege"`, `role = "workstation"`, `enabled = true`, `mode = "server"` und `url`. Optionale Werte weglassen, um den bisherigen Stand beizubehalten. Für eine ausdrückliche neue Standardwahl kann der Plan `default_tablet` angeben. Nicht mit `default_device` kombinieren.

## Aufruf aus T2med

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=datenpflege&geraet=2
```

Connect prüft zuerst den T2med-Kontext und die freigegebene FHIR-Adresse. Dann lädt es die Liste neu.

1. Bei `geraet=N` (1–999) hat eine gespeicherte lokale Zuordnung Vorrang. Nur ohne solche Zuordnung gilt die zentrale Nummer.
2. Ohne Nummer gilt das lokale Standardgerät. Ohne Standard und ohne lokale Zuordnungen ist die automatische Wahl auf genau ein vorhandenes iPad beschränkt.
3. Ist eine gespeicherte Kennung verschwunden, endet der Aufruf auch dann, wenn die Nummer wieder vergeben ist. Bei unbekannten, belegten oder nicht bereiten Geräten wechselt Connect nie auf ein anderes Ziel.
4. Für ein ungekoppeltes iPad öffnet sich nur der Kopplungsdialog. Der Browser erhält keinen T2med-Kontext. Die Auswahl ist an die ursprüngliche Gerätekennung und die Konfigurationsrevision gebunden. Nach erfolgreicher Kopplung muss der Vorgang erneut aus T2med gestartet werden.

## HTTPS-Vertrag

Alle Anfragen kommen aus Connect als HTTPS-POST mit `Content-Type: application/json` und `X-KienzleDoku-Connect: datenpflege/1.1`. Die bisherige Zertifikatsprüfung und das Pinning bleiben aktiv. Es gibt keine Weiterleitung, keine automatische Wiederholung einer Änderung, kein `Authorization`, keinen `Origin`, keine Cookies und keine Arbeitsplatzkennung.

| Ziel | JSON-Felder und Ergebnis |
|---|---|
| `/devices.php` | `action=list` liefert mit HTTP 200 eine Liste `devices`. Jeder Eintrag enthält `tablet`, `number`, `label`, `paired` und `revision`. |
| `/devices.php` | `action=add` mit `label` (1–60 Zeichen) und optional `number` als Ganzzahl (1–999) liefert mit HTTP 200 das neue `device`. Dann öffnet Connect die Kopplung. |
| `/devices.php` | `action=delete` mit `tablet`, unveränderter Geräte-`revision` und `confirm=true` nach Rückfrage. HTTP 200 bestätigt das Löschen. Bei `STALE` oder `BUSY` mit HTTP 409 wird die Liste neu geladen. Kein automatischer zweiter Löschversuch. |
| `/pairing.php` | `action=status`, `start`, `renew` oder `cancel` mit `tablet`. Status im Dialog, Erneuerung und Abbruch verwenden zusätzlich das aktuelle `ticket`. HTTP 200 enthält `paired` und je nach Aktion `stale` oder `pin`, `ticket` und `expires`. |
| `/launch.php` | Erst nach bestätigter Kopplung einmalig `tablet`, `kontextId`, `fhirBasisUrl` und `oAuthToken` übermitteln. Nur HTTP 201 mit `ok=true` bestätigt den Start. |

Erfolgsantworten enthalten `ok=true`. Connect verarbeitet bekannte Fehlercodes und gibt keine rohen Servermeldungen weiter. Das Kopplungsticket bleibt im Go-Prozess. Der QR-Code enthält nur die öffentliche Adresse `/pair.php?tablet=<Kennung>`. Der sechsstellige Code wird getrennt angezeigt. Er gilt maximal eine Stunde und verfällt nach fünf Fehlversuchen, Erneuerung oder Abbruch.

## Auf dem Linux-Server

In Connect 2.2 die Rolle `[datenpflege.service]` mit `enabled = true` freigeben. Optional `account = "kd-datenpflege"` setzen. Ein zusätzlicher Arbeitsplatz behält seine eigenen Geräteangaben. Für eine alte Einzelrolle gilt `mode = "local"`. Der Datenpflege-Dienst startet `kienzleconnect serve-datenpflege-stdio` und sendet eine Zeile mit `{}`. Neben der lokalen URL und dem Sitzungstoken liefert die Antwort `target`, `launch_urls` und `cdn_port`. Der Dienst prüft damit die zulässigen T2med-Adressen und bindet den Vorgang an das tatsächliche Ziel. Schließen der Standardeingabe beendet die Verbindung.

Die Schnittstelle erlaubt das Lesen von Encounter, Patient, Patientenakte und DocumentReference sowie referenzierten CDN-Dateien. Schreiben ist auf Patient mit If-Match, Observation und DocumentReference begrenzt. Die Zuordnung zu Patient und Fall prüft der Datenpflege-Dienst. Fehlgeschlagene Übertragungen werden nie automatisch wiederholt.

## Integrationstest

Mit Go, PHP, Node.js, Playwright und Chromium aus dem Connect-Projekt aufrufen. `KD_TEST_DATENPFLEGE_ROOT` bezeichnet die unveränderten Quellen des Datenpflege-Servers einschließlich `tests/router.php`. Für einen lokal installierten Browser bei Bedarf `CHROME_BIN` setzen.

```sh
(cd connect && go test -race ./... && go vet ./...)
testdir=$(mktemp -d)
(cd connect && go test -c -o "$testdir/connect.test" .)
export KD_TEST_CONNECT20="$testdir/connect.test"
node tests/ui_connect_certificates.cjs
KD_TEST_DATENPFLEGE_ROOT=/pfad/kienzledoku-datenpflege node tests/ui_connect_datenpflege.cjs
```

Der Test verwendet zwei temporäre Arbeitsplätze sowie einen isolierten PHP-Server auf Loopback. Er prüft unter anderem die Erneuerung eines Kopplungscodes, die Ablehnung einer veralteten Löschbestätigung und die erneute Vergabe derselben Nummer an ein anderes iPad.
