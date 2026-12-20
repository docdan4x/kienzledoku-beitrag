# kienzledoku 2.1.6 für Windows x64

Öffnen Sie `kienzledoku-2.1.6-windows-x64-setup.exe` im normalen Windows-Konto des Arbeitsplatzes. Sichern Sie vor einer Aktualisierung die bestehende Konfiguration und den Server. Halten Sie für den Systemschritt die Administratorfreigabe bereit.

### In fünf Schritten zur Einrichtung

1. **Komponenten auswählen.** Die Übersicht zeigt installierte Rollen und den Hardwarestand. Wählen Sie Praxisserver, KI-Server, Arbeitsplatz oder die Kombination aus Server und Arbeitsplatz. Sie können jede Vorauswahl ändern. Vorhandene Rollen lassen sich beim Abwählen behalten, deaktivieren oder gezielt entfernen. Ein bereits installierter Commander bleibt bei der Aktualisierung des Dienstes ausgewählt.
2. **Verbindungen prüfen.** Für lokale Fachdienste eine IPv4-Adresse aus der Liste wählen. Das Netz wird aus der tatsächlichen Präfixlänge ermittelt. Eigene Serveradressen bleiben erhalten. Die Standardports sind 8185 für Commander und 8443 bis 8446 für die Fachdienste. Belegte Ports werden unter Windows und bei der Einrichtung in WSL geprüft. Für T2med genügt der Servername oder die IP im Adressfeld. Prüfen Sie beim Verlassen des Felds die ergänzte FHIR-Adresse.
3. **Zertifikate bestätigen.** Bei T2med die Schaltfläche „FHIR und CDN prüfen“ wählen. Fingerabdrücke unabhängig mit der Praxisadministration abgleichen. Identische Zertifikate können Sie gemeinsam auswählen. Bei einer Abweichung die Ursache vor dem Ersetzen klären. „Ohne neue Pins fortfahren“ behält die bisherige Vertrauensprüfung bei. Nicht freigegebene Verbindungen können gesperrt bleiben. Bei einem reinen Commander entfällt dieser Schritt.
4. **Modelle und Dokumentation festlegen.** Diese Seiten erscheinen abhängig von der Auswahl. Die Zusammenfassung bietet direkte Sprünge zum Ändern der Einstellungen. Erst „Installieren“ startet die Einrichtung. Die Zertifikatsprüfung ist fünf Minuten gültig. Nach Ablauf, geändertem Zertifikat oder einer zwischenzeitlich geänderten Connect-Konfiguration erneut prüfen.
5. **Abschluss prüfen.** Die Liste der nächsten Schritte nennt die noch ausstehenden Prüfungen am Arbeitsplatz. Beim ersten Start nach einem erforderlichen Neustart dieselbe EXE öffnen und „Letzte Auswahl wiederaufnehmen“ wählen. Prüfen Sie die Einstellungen erneut. Bereits geprüfte Modelle werden wiederverwendet.

### Profil und Wiederaufnahme

„Profil speichern“ erzeugt eine JSON-Datei mit den gewählten Rollen, Adressen, dem CDN-Port und der Downloadoption. „Profil laden“ übernimmt diese Auswahl auf einem anderen Rechner. Prüfen Sie dort die lokalen Netzwerkadressen. Die lokale Wiederaufnahme nach einem unterbrochenen Installationsversuch verwendet dieselbe eingeschränkte Auswahl. Sie umfasst keine Token, Pins, Schlüsselpfade, Löschaufträge, individuellen Gerätezuordnungen oder GPU-Daten. Erneut benötigte Zugänge und Zuordnungen eingeben. Das Profil enthält Netzadressen und gehört in die Praxis.

### Wenn die Installation unterbrochen wird

Wählen Sie „Schritt erneut versuchen“ oder „Einstellungen korrigieren“. Beim erneuten Öffnen können Sie die letzte Auswahl wiederaufnehmen. Der Assistent prüft die Voraussetzungen und die gespeicherten Ergebnisse erneut. Geben Sie benötigte Zugangsdaten erneut ein und prüfen Sie Zertifikate vor jeder Freigabe. Geänderte, unvollständige oder zurückgenommene Schritte können erneut laufen. Beim Umstieg von 2.1.2 bis 2.1.5 prüft das Setup den Dienst erneut. Die bisherige WSL-Installation und geprüfte Modelle können weiterverwendet werden.

### Commander im Praxisnetz ab 2.1.6

Auf Windows 11 ab Build 22621 (22H2) verwendet der Serverdienst bei gewählter LAN-Freigabe das gespiegelte WSL-Netz. Derselbe Commander hört auf 127.0.0.1 und der gewählten IPv4-Adresse, jeweils auf TCP 8185. Die Adressen der Arbeitsplätze und ihr Zugang bleiben gleich. Reservieren Sie die gewählte IP möglichst im Router. Bei „Nur auf diesem Rechner“ bleibt der Commander auf localhost beschränkt. Ältere Windows-11-Builds verwenden für den Commander weiterhin die bisherige Windows-Weiterleitung.

Bei der Aktualisierung lassen Sie die WSL-Installation und die bisherigen Firewallregeln bestehen. Das Setup entfernt vor dem Dienststart eine eindeutig zugeordnete eigene Portweiterleitung und ihre bisherige Regel. Bei abweichenden Einträgen bricht es mit einem Hinweis ab. Die neuen Regeln heißen `KienzleDoku-WSL-8185` und `KienzleDoku-WSL-HV-8185`. Sie gelten für die gewählte IP und das lokale Subnetz. Bei einem Fehler im Dienst- oder Firewallschritt versucht das Setup, die zuvor entfernten eigenen Einträge wiederherzustellen.

Das Setup prüft die HTTP-Antwort lokal und über die gewählte IPv4-Adresse ohne HTTP-Proxy. Meldet es „Commander lokal bereit“, prüfen Sie die IP-Adresse und wählen Sie „Schritt erneut versuchen“. Der Assistent prüft die Firewall und den Netzwerkzugriff erneut. Unter „Commander-LAN.json“ im Diagnose-ZIP stehen Verbindungsart und Prüfergebnis. Testen Sie anschließend den Zugriff von einem anderen Arbeitsplatz.

Nach einer fehlgeschlagenen Firewallprüfung kann der ausschließlich lokal konfigurierte Commander bei einer Ersteinrichtung weiterlaufen. Dafür muss das Setup alle neuen Regeln nachweislich zurückgenommen haben. Es prüft außerdem die Windows-Firewallprofile und die lokale Erreichbarkeit. Die Freigabe und der automatische Start bleiben in diesem Fall offen. Wählen Sie nach Klärung der Meldung „Schritt erneut versuchen“. Bei einer bestehenden Installation oder einer unsicheren Rücknahme kann ein Neustart des Dienstes erforderlich sein.

„Diagnose speichern …“ öffnet den Windows-Dialog zur Wahl von Ordner und Dateiname. Die Datei `Firewall.json` im ZIP zeigt für geprüfte Regeln den Dienstport, die Windows- oder Hyper-V-Firewall, das Ergebnis und die gemeldeten Statuswerte. Die ZIP-Datei enthält ausgewählte Schritte, Fehlercodes und technische Prüfwerte. Rohprotokolle, Patientendaten, Zugangsdaten und freie Eingaben werden nicht übernommen. Sie entscheiden selbst über die Weitergabe.

## Einrichtung und Umstieg auf 2.1.6

Öffnen Sie das Setup im Windows-Konto des Arbeitsplatzes. Wählen Sie Arbeitsplatz, Server oder beide. Bestätigen Sie den administrativen Schritt erst nach der Prüfung der Zusammenfassung. Die Serverinstallation benötigt WSL2. Für den reinen Arbeitsplatz werden weder WSL noch die NVIDIA-Laufzeit eingerichtet.

### Nach einer unterbrochenen Systemeinrichtung oder LAN-Prüfung

Starten Sie das Setup 2.1.6 im bisherigen Windows-Konto und wählen Sie die gewünschten Fachdienste erneut. Bestätigen Sie den administrativen Schritt. Lassen Sie vorhandene Firewallregeln und die WSL-Installation bestehen.

Für OCR, Datenpflege, Befundwand und SumUp prüft das Setup die lokalen Windows- und Hyper-V-Regeln vor einer Änderung. Es legt fehlende Regeln an und aktualisiert geänderte IP-Adressen oder Subnetze. Nach dem Start prüft es die wirksamen Regeln für die ausgewählten TCP-Ports (standardmäßig 8443 bis 8446). Neue Hyper-V-Regeln heißen `KienzleDoku-WSL-HV-<Port>`. Passende ältere Regeln bleiben erhalten.

Windows kann für dieselbe Regel mehrere Statuswerte melden. Ab 2.1.4 erkennt der Installer beispielsweise `ProfileInactive, Enforced` bei einer für alle Profile konfigurierten Windows-Regel an. Ein ausschließlich inaktives Profil, ein zusätzlicher Fehler oder eine gesperrte Regel verhindern weiterhin den Abschluss. Für Hyper-V erfolgt eine eigene Prüfung.

Öffnen Sie die eingerichteten Module anschließend von einem anderen Arbeitsplatz im vorgesehenen Netz. Falls Windows den Zugriff verweigert, kopieren Sie die Fehlerdetails mit Port und Befehl für den Support. Deaktivieren Sie die Firewall nicht. Die Auswahl der Netzwerkfreigabe für den Commander betrifft Port 8185. Die gewählten Fachdienste haben eigene Freigaben.

### Befundwand unter Windows aktualisieren

Wählen Sie bei einer bestehenden Installation den Befundwand-Server erneut aus. Wenn der erste Versuch zurückgenommen wurde, wählen Sie das Modul zur Einrichtung aus. Windows prüft beim Start nach der Umstellung sowohl `kienzledoku-befundwand.service` als auch `kienzledoku-befundwand-apache.service`. Öffnen Sie die Befundwand danach von einem zugelassenen Arbeitsplatz aus.

Meldet das Setup eine ältere Apache-Site, lassen Sie `/etc/apache2/sites-enabled/kienzledoku-befundwand.conf` in der WSL-Distribution des Dienstkontos gezielt prüfen. Der Installer deaktiviert die alte Site nicht selbst. Lassen Sie andere Webserver und deren Konfiguration unverändert. Wiederholen Sie das Setup nach Klärung des Konflikts.

### Arbeitsplatz

Connect 2.2.0 übernimmt das gemeinsame Protokoll `kienzledoku://` und die T2med-Verbindung. Die zentrale Konfiguration liegt in `%ProgramData%\KienzleDoku\kienzledoku.toml`. Beim Speichern und beim Freigeben oder Widerrufen von Zertifikaten fragt Windows bei Bedarf nach Administratorrechten. Bei Abbruch bleibt die bisherige Datei erhalten. Falls zwischenzeitlich Änderungen gespeichert wurden, öffnen Sie die Einstellungen erneut. Die lokalen Record-Einstellungen bleiben im Benutzerprofil. Für ein selbst signiertes Zertifikat die CA angeben oder den Fingerabdruck über Connect prüfen. In Record und Connect müssen das Ziel und die CA zusammenpassen.

Im Startmenü stehen Connect und die Modulverwaltung sowie die gewählten Programme bereit. Diktat 1.1 installiert Record mit. KienzleBench 1.4 liegt bei. SMS 2.1.2 enthält den lokalen Adapter und PHP für den Direktversand. Wenn eine für den Adapter geeignete systemweite Python-Laufzeit fehlt, richtet das Setup das enthaltene Python 3.12 unter `%ProgramFiles%\Python312` ein. Versandweg und Anbieterzugänge anschließend in SMS einrichten.

**SMS aus einer früheren Installation reparieren.** SMS bei der Aktualisierung erneut auswählen. Auch bei unverändertem SMS-Modul 2.1.2 setzt der Installer die Rechte für den Programmordner und seine Dateien neu. Normale Benutzer erhalten Lese- und Ausführungsrechte. Die Einrichtung prüft die Lesbarkeit anschließend im ursprünglichen Konto. Versanddaten, Aufträge und der Sicherungsordner behalten ihre eigenen Zugriffsrechte. Öffnen Sie „KienzleDoku SMS“ im Startmenü als normaler Benutzer. Prüfen Sie das Öffnen des Einstellungsfensters ohne SMS-Versand.

### Record einrichten

Wählen Sie unter **Windows → Einstellungen → System → Sound → Eingabe** das Diktiermikrofon als Standard. Lassen Sie das Mikrofonfeld in Record leer oder wählen Sie „Standardmikrofon“. Ein gezielt ausgewähltes Gerät bleibt auch vor der ersten Aufnahme ausgewählt. Prüfen Sie in den Record-Einstellungen über „Mikrofon 3 Sekunden testen“, ob ein Signal ankommt.

Der Commander-Zugang bleibt bei „KI-Dienste prüfen“ und anderen Aktionen bis zum Speichern als verdeckte Eingabe erhalten. Ein leeres Feld lässt den gespeicherten Zugang unverändert. Beim Wechsel der Commander-Adresse wird die neue Eingabe verworfen. Prüfen Sie die Zieladresse vor der Eingabe. Bei Fehler 401 kontrollieren Sie Zugang und Commander-Adresse.

Der Globus in Record schaltet die mehrsprachige Aufnahme ein. Für Deutsch und Mehrsprachig sind die Sprechpausen getrennt einstellbar. Der Commander verwendet für die deutschsprachige Dokumentation einen eigenen, separat bearbeitbaren Prompt für mehrsprachige Gespräche. Unveränderte ältere Standardtexte werden aktualisiert. Eigene Texte bleiben erhalten.

### Module verwalten

Wählen Sie im Setup die bisher installierte Rolle ab und wählen Sie danach die gewünschte Aktion. „Unverändert lassen“ behält die Rolle. „Connect-Freigabe deaktivieren“ behält die Einstellungen und entzieht die Freigabe. „Diese Rolle entfernen“ betrifft nur die angegebene Rolle. Prüfen Sie vor der Bestätigung die Zusammenfassung. Die Dienstrolle in WSL und der Arbeitsplatz desselben Fachmoduls sind getrennt. KienzleBench 1.4 wird mit Record oder Commander automatisch im Startmenü eingerichtet.

### Universalzugang

Der Commander unterstützt zusätzlich die Schnittstelle `/universal/v1` mit Vorrang für Record. Sie nutzt dieselbe Netzwerkfreigabe und denselben Zugangsschutz. Beispiele für Streaming, JSON-Schema und WAV stehen in [Universalzugang](../docs/universal.md).

### Windows-Dienst

Der Dienst `KienzleDoku` verwendet das lokale Konto `KDService`. Windows startet ihn automatisch beim Hochfahren. Über „KienzleDoku Server – Dienste“ können Sie den Dienst in der Windows-Diensteverwaltung anhalten oder starten. Der Status „Wird ausgeführt“ bezeichnet den Dienstprozess. Erst `Ready=true` in `Logs\service.json` bestätigt die Bereitschaft der ausgewählten Dienste. Bei Fehlern zuerst `Logs\installation.log` und `Logs\service.log` prüfen.

Der Standardpfad ist `C:\kienzledoku`. Bei der Ersteinrichtung ist auch ein anderes lokales Laufwerk möglich. Verwenden Sie für Updates den bisherigen Pfad. `Server` enthält die Programmdateien, `WSL` die virtuelle Festplatte, `Config` die geschützten Einstellungen, `Modelle` das Downloadarchiv, `Logs` die Protokolle und `Temp` die Zwischenablage.

Für den Wechsel von 1.x das Konto der bisherigen Serverinstallation verwenden. Alle laufenden Aufnahmen abschließen. Für die Kopie der bisherigen virtuellen Festplatte wird vorübergehend zusätzlicher Platz benötigt. Das Setup beendet den bisherigen Server und prüft die Kopie per SHA-256. Die ursprüngliche WSL-Registrierung bleibt als Reserve erhalten. Die neue Registrierung gehört dem Dienstkonto. `wsl --list` im Arbeitsplatzkonto zeigt dessen Registrierung nicht an. Niemals beide Server gleichzeitig starten. Bei abgebrochener Migration zuerst den Dienststatus prüfen. Ist der neue Dienst inaktiv, lässt sich die alte Installation im ursprünglichen Konto starten. Kopien der Einstellungen stehen unter `%LOCALAPPDATA%\kienzledoku-server\Sicherung-…` bereit.

**Modelle nur in WSL behalten** überträgt neue Downloads einzeln und entfernt jeweils nur den eigenen Download nach bestätigter SHA-256-Prüfung. Bei der zweiten Option bleiben neue Dateien zusätzlich im gewählten Modellordner. Bereits vorhandene Archive werden als Quellen verwendet und bleiben erhalten. Bei einer erforderlichen Windows-Aktualisierung nach dem Neustart dieselbe Setup-EXE erneut öffnen.

### Fachmodule

Am Arbeitsplatz die HTTPS-Adresse des jeweiligen Servers eingeben. Lokale Fachdienste verwenden die gewählte Praxis-IP und benötigen Windows 11 ab 22H2 mit aktuellem WSL2 und gespiegeltem Netzwerk. Die Komponenten lassen sich ohne lokalen Commander wählen.

- OCR 4.1.1 verwendet Port 8443. Bei Neuinstallation gilt die Einzelbestätigung vor dem Schreiben in die Akte. Für eine reine Leseinstallation „Nur lesen“ wählen. Bei Updates bleibt die Betriebsart ohne explizite Änderung erhalten.
- Richten Sie zuerst den Datenpflege-Server 1.1.0 unter Linux bzw. in WSL2 ein. Standard ist HTTPS auf Port 8444. Ein eigener konfigurierter Port bleibt erhalten. Bei der Neueinrichtung ist die IP-Beschränkung für die iPad-Verwaltung ausgeschaltet. **Alle Rechner mit Zugriff auf den Datenpflege-Dienst können dann ohne PIN praxisweit iPads hinzufügen oder löschen.** Bei einem Update bleibt die bisherige Auswahl voreingestellt. Zum Aufheben einer bisherigen Beschränkung, etwa auf `127.0.0.1/32`, entfernen Sie den Haken und prüfen die Zusammenfassung.
- Für eine Beschränkung der iPad-Verwaltung wählen Sie die Option auf dem Server. Geben Sie einzelne feste oder per DHCP reservierte IPv4-Adressen oder ganze Netze durch Komma getrennt ein. Aus `192.168.3.92/24` wird automatisch `192.168.3.0/24`. Ohne Präfix gilt die Freigabe nur für die einzelne Adresse. Prüfen Sie die berechneten Netze vor dem Start. Die Option gilt nur für `/devices.php` und `/pairing.php`. HTTPS, die Firewall und die T2med-Prüfung beim Patientenstart bleiben bestehen.
- Am Arbeitsplatz genügt die HTTPS-Adresse des Servers, bei Bedarf mit CA-Zertifikat oder separat geprüftem Zertifikatsfingerabdruck. Arbeitsplatzkennung, Schlüsseldatei, Geräteliste und PIN müssen Sie im Installer nicht eintragen. Verwalten Sie iPads und das Standardgerät in Connect 2.2.0. Vorhandene Zuordnungen und Zertifikate bleiben beim Rollenwechsel erhalten. Bei einem inkompatiblen Altformat richten Sie die Zuordnung in Connect neu ein. Lassen Sie alte Dateien bestehen.
- Befundwand 1.6.4 verwendet einen eigenen Apache-Dienst in WSL. HTTPS läuft auf der gewählten IPv4-Adresse an Port 8445. Der interne Dienst lauscht standardmäßig auf `127.0.0.1:18765`. Prüfen Sie das vorgeschlagene Praxisnetz. Die Ports 80 und 443 bleiben anderen Webservern überlassen.
- SumUp 1.5.2 verwendet Port 8446. Für Tests die Simulation wählen. Für den Livebetrieb Praxisangaben, App-ID, Händlercode, Terminal-ID und beide verdeckten Schlüssel eingeben. „SumUp später einrichten“ stellt die Einrichtung zurück. Vorhandene Rollen bleiben dabei erhalten.

Unter „Erweitert“ sind Beispiele für die ausgewählten Rollen verfügbar. Vor der Bestätigung alle Beispieldaten ersetzen und unbenutzte Abschnitte weglassen. Die automatische Prüfung führt keine Patientenübernahme oder Zahlung aus. Prüfen Sie nach einem Neustart ohne Anmeldung die Erreichbarkeit von einem zweiten Arbeitsplatz. Kontrollieren Sie anschließend Anmeldung, Abmeldung und Benutzerwechsel sowie das Öffnen einer Testakte aus T2med.


Für ein Probediktat in den Record-Einstellungen **Testpatient öffnen** wählen. Aufnahme, Transkription und Dokumentation verwenden den eingerichteten Commander und benötigen keine T2med-Verbindung.

Client: Windows 10/11 x64, Mikrofon, Microsoft Edge WebView2 und Microsoft Visual C++
v14 Redistributable **x64** für die lokale Sprachaktivitätserkennung. Python, PortAudio,
Connect und das native Aufnahmefenster sind enthalten. Fehlt WebView2, lädt der
Installer den Microsoft-Installer und prüft dessen Signatur vor dem Start.
Fehlen die für VAD benötigten C++-Bibliotheken, installiert das Setup das signierte
Microsoft-Redistributable mit sichtbarer Statusmeldung und Administratorabfrage.
Anschließend prüft es die tatsächliche VAD-Ausführung, bevor eine Serverinstallation
oder ein Clientaustausch beginnt. Fehlermeldungen enthalten die ursprüngliche Ursache.
Ein erforderlicher Neustart wird ausdrücklich angezeigt. Die Python-Abhängigkeiten
werden beim Build einschließlich Windows-spezifischer Anforderungen geprüft.
Commander: Windows 11 x64, WSL2, NVIDIA mit Compute Capability 7.5 oder neuer, mindestens 4 GiB VRAM,
ausreichend RAM und Speicherplatz. Die KI-Modelle werden nur nach Auswahl geladen.

KienzleFon kann die Sprachaktivitätserkennung im Whisper-Server für einzelne Anfragen an `/v1/asr/final-block` mit dem Formularfeld `kienzlefon_vad=true` einschalten. Bei reiner Stille liefert der Server ein leeres Transkript und `vad_no_speech=true`. Standardmäßig ist die Option aus.

Bei einem Fehler zeigt der Windows-Assistent den betroffenen Schritt. Über „Fehlerdetails kopieren“ lassen sich Version und Diagnose weitergeben.

Beim Aufruf aus T2med fordert Record den Vordergrund und den Tastaturfokus an. Zum Prüfen in einer T2med-Testakte den Record-Knopf klicken und nach Erscheinen des Fensters ohne weiteren Mausklick Tab drücken. Die sichtbare Fokusmarkierung sollte sich in Record bewegen.

Vor der Übernahme in T2med muss die Dokumentation über die Checkbox bestätigt werden. Fortsetzen der Aufnahme oder eine neue Zusammenfassung setzen die Bestätigung zurück.

„Sehr gründlich“ bietet zusätzlich Bonsai 2 27B PTQ1_0 ohne Thinking mit 8.192 Token Kontext sowie Qwen4 35B-A3B UD-IQ3_XXS ohne MTP und UD-Q4_K_M mit integriertem MTP mit jeweils 32.768 Token. Für Qwen4 lädt der Installer beide GGUF-Teile. WSL baut die zur Modellauswahl gehörenden Laufzeiten.

Der Assistent verwendet das mit Windows gelieferte Windows PowerShell 5.1 und
WebView2 für die gemeinsame Oberfläche. Windows Forms zeigt die Vorbereitung
und den Startmenü-Deinstaller. Für den Client sind weder WSL noch eine NVIDIA-GPU erforderlich.
T2med und Commander müssen vom Client erreichbar sein. Internet wird für fehlende
WebView2-/Serverlaufzeiten und Modelldownloads benötigt; bei zugriffsbeschränkten
Modellen zusätzlich ein freigeschaltetes Hugging-Face-Konto mit Read-Token.
Die Serverinstallation benötigt aktivierte CPU-Virtualisierung, ein lokales
beschreibbares Laufwerk und Administratorrechte für die Windows-/WSL-Einrichtung;
ein Neustart kann erforderlich sein. RAM und Speicherbedarf hängen von der
Modellauswahl ab. Siehe auch [Microsofts WebView2-Systemunterstützung](https://learn.microsoft.com/en-us/microsoft-edge/webview2/#supported-platforms).

Im Modell- und Dokumentationsschritt lassen sich mehrere Modelle installieren, die aktiven
Stufen zuordnen, Dokumentationsfelder auswählen und der Commander-Prompt anzeigen,
bearbeiten oder auf Standard setzen. Token-Schutz ist standardmäßig aus.
Ein anderer Commander kann die LLM-Verarbeitung übernehmen. Whisper kann auf den
ersten Audioblock warten und bleibt nach der LLM-Verarbeitung entladen.

In T2med **Drittanbieter-Zugriffe verwalten → Per Produktcode aktivieren** öffnen,
als Produktcode **`kienzledoku`** eingeben und bestätigen. Danach erscheint
**Dr. Thomas Kienzle - KienzleDoku** mit einem **grünen Statuspunkt**. Der Installer zeigt diese Schritte auch als Bildanleitung. Die offizielle Ausgabe
1.8 enthält den endgültigen Hersteller-Key. Für die URL den aktivierten
**KienzleDoku**-Eintrag verwenden.

Die Clienteinrichtung fragt T2med, Commander und einen optionalen Commander-Token
ab. Alle KI-Dienste laufen verpflichtend über Commander; die Vorgabe für neue
externe Clients ist `http://10.0.83.140:8185`. Bestehende Adressen bleiben erhalten,
eine gemeinsame Installation verwendet den lokalen Commander. Am Ende erscheinen die kopierbare Drittanbieter-Adresse, die kurze Anleitung
und der Link zur vollständigen GitHub-Dokumentation. Technische Einstellungen
liegen unter `%LOCALAPPDATA%\kienzledoku record`; Aufnahmen und Entwürfe bleiben
im Arbeitsspeicher. Vor einer Aktualisierung offene Aufnahmen übernehmen oder
bewusst schließen. Das Setup beendet keine Aufnahme automatisch.

Der Installer und das Hilfsprogramm `kienzledoku_window.exe` sind ohne Windows-Herausgebersignatur. Wenn das Fenster ausbleibt oder die Meldung WebView2 nennt, prüfen Sie zuerst **Windows-Sicherheit → Schutzverlauf** auf eine Blockierung durch die Intelligente App-Steuerung. Prüfen Sie auch die WebView2-Laufzeit. Lassen Sie die Schutzfunktionen eingeschaltet.
Das Paket wurde auf macOS für Windows gebaut und anschließend entpackt und auf
unveränderte Nutzlast geprüft. Ein tatsächlicher Windows-/WSL-/Mikrofontest dieser
Ausgabe steht aus.

Für den Paketbau `installer/build_desktop.py --tools /Pfad/zum/geprüften/Toolcache --suite-directory /Pfad/zu/dist --product-key-file /Pfad/zum/privaten/Herstellerzugang` verwenden.
Die Versionen und SHA-256-Werte der Abhängigkeiten stehen in
`windows/runtime-lock.json`. Bestehende Ausgabedateien werden nicht überschrieben.
Der bisherige MSVC-/Inno-Build unter `windows/build.ps1` bleibt für den separaten
Client verfügbar.

## Fortsetzen nach dem Abschlussfehler in 1.7.2

Seit 1.7.3 korrigiert ist der Abbruch mit „Complete-CodeUpdate wurde nicht erkannt“.
Den neuen Installer im selben Windows-Konto öffnen und die bisherigen Komponenten
wählen. Vorhandene Konfiguration und geprüfte Modelle werden übernommen. Eine
vorherige Löschung der WSL-Umgebung ist für diese Korrektur nicht nötig.

Promptvorlagen werden ausdrücklich als UTF-8 gelesen. Ein exakt erkannter,
fehlerhaft eingelesener Standardprompt aus 1.7.2 wird korrekt vorbelegt und bei der
Serverinstallation gespeichert; individuell angepasste Prompts bleiben erhalten.
Bei einem individuell angepassten Prompt mit falschen Zeichen kann der Text im
Wizard korrigiert oder bewusst über den Standardknopf ersetzt werden.

## Deinstallieren

Vorher alle Aufnahmen abschließen. Im Setup oder im Startmenü „kienzledoku deinstallieren“ öffnen. Bei der Dienstinstallation von 2.1.6 hält die Serveroption den Dienst an und deaktiviert ihn. Daten, WSL-Registrierung, Modelle und Dienstkonto bleiben für die erneute Einrichtung erhalten. Der Arbeitsplatz-Deinstaller entfernt Record. Gemeinsam genutzte Programme wie Connect sowie die zusätzlichen Module bleiben installiert.

Sprechertrennung: immer geladen, mit Whisper oder seriell. Aufnahmeabschnitte
enden nach maximal zwei Stunden kontrolliert; anschließend ist Fortsetzen möglich.

Für 4-GB-GPUs Gemma E2B QAT Q4 oder Qwen3.5 4B Q4 mit Whisper Turbo 8 Bit,
verschärft serieller Verarbeitung und serieller Sprechertrennung wählen.
LLM und Sprechertrennung können optional je einen anderen Commander nutzen.

KienzleBench 1.4 lässt sich nach der Installation im Windows-Startmenü über **KienzleBench** öffnen. Das Programm liegt unter `%LOCALAPPDATA%\Programs\KienzleBench` und ist im ZIP auch separat startbar.

## Modellwechsel und KienzleBench in Version 2.1.6

In Record können Sie für eine neue Zusammenfassung eines vorhandenen Transkripts ein installiertes Modell wählen. Das resident konfigurierte Modell ist vorausgewählt. Bei der automatischen Speicherstrategie gibt der Commander zuerst das bisherige LLM frei. Auf der Ziel-GPU vergleicht er den freien Speicher mit dem gemessenen Bedarf des neuen Modells plus 1.024 MiB. Alternativ können Sie beim Modellwechsel die Audio-Modelle jedes Mal gemäß ihrer Betriebsart entladen lassen.

Für die Sprechertrennung gibt es drei Betriebsarten. **Immer geladen** hält pyannote bei der Nachanalyse bereit. **Zusammen mit Whisper** koppelt die Ladezeit an Whisper. **Seriell** lädt pyannote für die Sprechertrennung zwischen Transkription und Zusammenfassung. KienzleBench 1.4 kann für eine Messung ausdrücklich das Entladen von pyannote anfordern. Bei Sitzungsende oder Ablauf der Sitzungsfrist stellt der Commander den regulären Betrieb wieder her.

Unter **Sehr gründlich** steht außerdem Qwen4 35B-A3B UD-IQ4_XS ohne MTP zur Wahl. Die gemessene Prozessspitze beträgt 19.714 MiB. Für UD-Q4_K_M mit integriertem MTP werden mehr als 24 GB VRAM empfohlen.

Beim erneuten Setup können Sie vorhandene, abgewählte Dokumentationsmodelle einzeln zur Bereinigung markieren. Nach Ihrer Bestätigung und erfolgreicher Installation prüft der Installer die Dateien in WSL vor dem Entfernen. Das Windows-Modellarchiv, gemeinsam genutzte Dateien und eigene Änderungen bleiben erhalten.
