# KienzleDoku Connect einrichten

[Übersicht](../README.md) · [Installation](installation.md) · [T2med-Knöpfe](t2med.md) · [Fehlerhilfe](#fehlerhilfe)

**Welche Version haben Sie?** Das [Linux-Paket 2.1.1](installation.md#linux) enthält Connect 2.1.0. In KienzleDoku 1.9.2 öffnen Sie direkt die Record-Einstellungen und richten den [Record-Knopf](t2med.md#record) ein. Die Hinweise zu Connect 2.2 sind eine Vorschau für die neue iPad-Verwaltung.

**Sie möchten aus T2med ein Modul öffnen?** Richten Sie Connect auf dem Rechner ein, an dem Sie den Knopf drücken. Läuft das Modul als Dienst auf einem Praxisserver, braucht auch der Server eine eigene Einrichtung. Die Connect-Einstellungen gelten für alle Benutzer **dieses Rechners**. Die iPad-Liste der Datenpflege wird ab Connect 2.2 gemeinsam auf dem Praxisserver verwaltet.

| Was möchten Sie einrichten? | Hier geht es weiter |
| --- | --- |
| Gespräche aufnehmen und Befunde lesen | [Arztzimmer mit Record und Befundwand](#arztzimmer-mit-record-und-befundwand) |
| Zahlungen, SMS oder zwei iPads am Empfang | [Anmeldung](#anmeldung-mit-sumup-sms-und-datenpflege) · [iPads koppeln](#ipads-zuordnen-und-koppeln) |
| Einen Dienst für mehrere Arbeitsplätze bereitstellen | [Praxisserver](#praxisserver-ohne-arbeitsplatz) |
| Auf demselben Rechner arbeiten und einen Dienst betreiben | [Beide Rollen am Beispiel OCR](#arbeitsplatz-und-ocr-dienst-auf-demselben-rechner) |
| Ein Zertifikat prüfen oder erneuern | [Zertifikate](#zertifikate-prüfen-und-erneuern) |

Die Bilder zeigen **Connect 2.1.0** und die neue iPad-Verwaltung in **Connect 2.2.0** mit fiktiven Daten. Ersetzen Sie Adressen mit `.invalid`, Kennungen und Ports durch die Angaben Ihrer Praxis. Bei einer bestehenden Installation gelten die dort eingerichteten Ports.

## Connect öffnen

1. Installieren Sie die benötigten Programme über die [Modulverwaltung](installation.md). Ein Häkchen in Connect erteilt eine Freigabe. Die Installation und den Start eines Serverdienstes übernimmt der Installer.
2. Öffnen Sie **KienzleDoku Connect** ohne Patientenaufruf. Auf dem Linux-Desktop können Sie `kienzleconnect --settings` aufrufen. Bei Installationen mit separater Connect-App finden Sie sie unter Windows im Startmenü, auf dem Mac unter **Programme**. Für einen [Linux-Server ohne Bildschirm](technik.md#grafische-verwaltung-auf-linux-ohne-desktop) gibt es einen eigenen Zugang.
3. Der Browser zeigt oben den Speicherort der gemeinsamen Einstellungen. Prüfen Sie die vom Installer übernommenen Werte. Klappen Sie unter **Module** den gewünschten Namen auf.
4. Bearbeiten Sie zunächst die [T2med-Verbindung](#t2med-verbindung) und anschließend die [Module](#welche-häkchen-brauche-ich). Schließen Sie die Ersteinrichtung mit **Speichern** ab.

![Connect am Arztarbeitsplatz mit T2med-Verbindung, leerer Zertifikatsliste und den aktiven Modulen Record und Befundwand](images/connect-uebersicht.png)

Hier sind **2 von 6** Modulen aktiv. Bei Record und SMS bezeichnet **Lokal** den Startort. Der Schalter rechts zeigt, ob der Start erlaubt ist. Bei den übrigen Modulen zeigt die Zeile **Aus**, **Arbeitsplatz**, **Dienst** oder **Beide Rollen**. Ein Modul mit beiden Rollen zählt einmal.

**Speichern** übernimmt die gesamte Seite. **Verwerfen** lädt den gespeicherten Stand. Sobald **Systemweit gespeichert** erscheint, beenden Sie die Sitzung mit **Schließen**. Die lokale Einstellungsseite endet nach 30 Minuten. Öffnen Sie bei Bedarf Connect erneut. Die einmalige Browseradresse ist vertraulich und eignet sich nicht als Lesezeichen.

## T2med-Verbindung

Unter **T2med · FHIR und CDN** geht es um zwei Anschlüsse desselben T2med-Servers. FHIR stellt den Zugriff auf die Akte bereit. Über den CDN-Anschluss laden Module zum Beispiel Dokumente aus der Akte.

![Aufgeklappte T2med-Einstellungen mit FHIR-Adresse, CDN-Port und den beiden optionalen Feldern](images/connect-t2med.png)

**FHIR-Adresse** und **CDN-Port** finden Sie direkt unter der Überschrift.

1. Geben Sie die vollständige HTTPS-Adresse mit dem Pfad `/aps/fhir/api/r4` ein, etwa `https://t2med.praxis.invalid:16567/aps/fhir/api/r4`. Die Vorgabe `127.0.0.1` meint den Rechner, auf dem Connect läuft. Für einen anderen T2med-Server brauchen Sie dessen erreichbaren Namen oder IP-Adresse.
2. Geben Sie beim CDN nur die Portnummer ein. Voreingestellt ist `16570`. Connect übernimmt den Rechnernamen aus der FHIR-Adresse.

Öffnen Sie **Zertifikat und zusätzliche Aufrufadressen** nur, wenn Ihre Einrichtung weitere Angaben erfordert.

- **Pfad zur CA-Datei** kann leer bleiben, wenn die Systemzertifikate ausreichen. Falls Ihre Praxis eine eigene Zertifizierungsstelle (CA) verwendet, geben Sie den vollständigen lokalen Pfad zur PEM-Datei Ihrer Praxis-IT an. Er gilt für FHIR und CDN.
- **Zusätzlich erlaubte FHIR-Adressen im T2med-Aufruf** bleibt im Normalfall leer. Falls T2med denselben Server unter einem weiteren bestätigten Namen meldet, tragen Sie pro Zeile eine vollständige FHIR-Adresse ein.

Eine zusätzliche Adresse gilt nur für den eingehenden Aufruf. Das eingestellte Verbindungsziel bleibt bestehen. So kann T2med im Aufruf den Kurznamen `https://t2med:16567/aps/fhir/api/r4` verwenden, während Connect den vollständigen Namen nutzt. Lassen Sie vor dem Eintrag bestätigen, dass beide Namen dieselbe T2med-Installation bezeichnen. Prüfen Sie bei einem Servermodul auch die Freigabe auf dessen Server.

Wählen Sie **Verbindung prüfen** und lesen Sie **beide** Ergebnisse. Dieser Test prüft die verschlüsselte Verbindung und das Zertifikat. Er sendet keine Patientenanfrage und prüft noch keine Zugriffsrechte auf Akten.

## Zertifikate prüfen und erneuern

**Regulär vertrauenswürdig** bedeutet, dass die Prüfung mit den hinterlegten Zertifikaten erfolgreich war. Sie können mit **Zurück** fortfahren. Eine leere Liste unter **Gespeicherte Zertifikate** ist dann normal.

Beim **Pinnen** merkt sich Connect das einzelne Serverzertifikat für eine bestimmte Adresse mit Port. Damit legen Sie fest, welches Zertifikat der Server bei künftigen Verbindungen vorzeigen muss.

Im Beispiel verwenden beide Anschlüsse dasselbe selbstsignierte Zertifikat. Connect sperrt die Verbindung zunächst. Der abgebildete Fingerabdruck gehört nur zum Beispiel.

![Verbindung prüfen mit gesperrtem FHIR- und CDN-Anschluss, SHA-256-Fingerabdrücken und gemeinsamer Freigabe](images/connect-zertifikate.png)

1. Prüfen Sie bei **Verbindung gesperrt** zuerst den Servernamen, den Port, den Gültigkeitszeitraum und den Hinweis bei **Reguläre Prüfung**. Korrigieren Sie falsche Adressen oder eine fehlende CA-Datei und prüfen Sie erneut.
2. Soll Connect ein bestimmtes Zertifikat ausdrücklich akzeptieren, vergleichen Sie den **vollständigen SHA-256-Fingerabdruck** mit der Anzeige direkt am Server oder mit einer unabhängig eingeholten Angabe Ihrer Praxis-IT. Bei unklarer Herkunft oder Abweichung **Zurück** wählen und die Ursache klären.
3. **Prüfen Sie vor der Freigabe alle offenen Eingaben. Beim Pinnen speichert Connect zugleich die übrigen Einstellungen.** Wählen Sie nach erfolgreichem Abgleich **Zertifikat pinnen**. Bei identischen Zertifikaten bietet Connect **FHIR und CDN gemeinsam pinnen** an. Bei verschiedenen Zertifikaten prüfen und bestätigen Sie jeden Anschluss einzeln. Öffnen Sie dazu nach der ersten Freigabe erneut **Verbindung prüfen**.
4. Prüfen Sie die Verbindung erneut. **Freigegeben · Zertifikat stimmt überein** bestätigt die Bindung an genau dieses Zertifikat für den jeweiligen Rechnernamen und Port.

**Nach einem Zertifikatswechsel** blockiert ein vorhandener Pin das neue Zertifikat auch dann, wenn dessen reguläre Prüfung erfolgreich ist. Vergleichen Sie **Bisher · SHA-256** und **Neu · SHA-256**. Lassen Sie sich den Wechsel und den neuen Fingerabdruck unabhängig bestätigen, bevor Sie neu pinnen. Abgelaufene oder noch nicht gültige Zertifikate bleiben gesperrt.

**Freigabe aufheben.** Speichern oder verwerfen Sie andere Änderungen. Öffnen Sie unter **Gespeicherte Zertifikate** den Eintrag mit dem richtigen Port und bestätigen Sie **Freigabe widerrufen**. Danach gilt für diesen Anschluss wieder die reguläre Prüfung. Eine Freigabe in Connect ändert weder die Einstellungen des Browsers noch die des iPads.

## Welche Häkchen brauche ich?

Bei **OCR, SumUp, Befundwand und Datenpflege** beantworten Sie für jedes Modul zwei Fragen.

1. Starten Sie das Modul an diesem Rechner aus T2med? Dann setzen Sie **An diesem Arbeitsplatz verwenden**.
2. Läuft auf diesem Rechner der Dienst, der selbst über Connect auf T2med zugreift? Dann setzen Sie **Dienst auf diesem Rechner freigeben**.

| Nutzung dieses Rechners | Arbeitsplatz | Dienst |
| --- | :---: | :---: |
| T2med-Knopf für einen entfernten Dienst | Ja | Nein |
| Lokale OCR-App oder lokale Befundwand | Ja | Nein |
| Nur Server für andere Arbeitsplätze | Nein | Ja |
| Eigener Dienst und T2med-Knopf | Ja | Ja |
| Modul ungenutzt | Nein | Nein |

**Betriebsort am Arbeitsplatz** erscheint bei OCR und Befundwand. Mit **Lokales Programm** startet Connect den installierten Modulstarter. Mit **Über einen Server** verwendet es eine HTTPS-Adresse. Auch ein Dienst auf demselben Rechner wird über seine HTTPS-Adresse angesprochen. SumUp und Datenpflege verwenden am Arbeitsplatz immer einen Server.

| Eingabe | Wann wird sie gebraucht? |
| --- | --- |
| **Pfad zum Modulstarter** | Für einen lokalen Starter den vom Installer gesetzten vollständigen Dateipfad verwenden. Wählen Sie die Startdatei des Moduls. Connect selbst und ein bloßer Ordner sind hier falsch. |
| **Serveradresse** | `https://`, Rechnername und gegebenenfalls Port. Lassen Sie Seitenpfade, FHIR-Pfad, Zugangsdaten und Zusätze weg. |
| **CA-Datei für den Modulserver** | Nur bei Bedarf den vollständigen Pfad zur passenden CA-Datei angeben. Dieser Eintrag gilt für den jeweiligen Modulserver. |
| **Linux-Dienstkonto (optional)** | Bei einer Kontobindung den Namen des tatsächlichen Linux-Kontos eintragen, unter dem der Dienst läuft. Die Vorgabe des Installers beibehalten. Leer bedeutet keine Kontobindung. |

### Was prüfen die drei Schaltflächen?

- **Einrichtung prüfen** sucht den lokalen Starter. Bei Record gleicht Connect zusätzlich die benutzerbezogenen Verbindungsdaten ab.
- **Verbindung prüfen** prüft unter T2med beide Anschlüsse und innerhalb eines Moduls nur den angegebenen Modulserver.
- **Diensteinrichtung prüfen** kontrolliert die Freigabe, ein eventuell eingetragenes Linux-Konto und die T2med-CA. Ob der Dienst tatsächlich läuft und die richtige Testakte öffnet, prüfen Sie anschließend am Arbeitsplatz.

## Praxisbeispiele

### Arztzimmer mit Record und Befundwand

Sie möchten ein Gespräch aufnehmen und bei Bedarf frühere Befunde ansehen. Der Commander und die Befundwand laufen bereits auf dem Praxisserver.

1. Öffnen Sie **Record** ohne Patientenaufruf. Wählen Sie unter **FHIR-Verbindung** den Eintrag **Über Connect**. Tragen Sie dieselbe FHIR-Adresse und denselben CA-Dateipfad wie in Connect ein. Ist der Pfad dort leer, lassen Sie ihn auch in Record leer.
2. Geben Sie in **Record** die **Commander-Adresse** ein, zum Beispiel `http://praxisserver.invalid:8185`. Speichern Sie und wählen Sie **KI-Dienste prüfen**. Ein [Probediktat](bedienung.md#probediktat-ohne-t2med) testet Mikrofon und KI ohne Zugriff auf T2med.
3. Aktivieren Sie **Record** in Connect. Klappen Sie die Zeile auf und wählen Sie **Einrichtung prüfen**. Jedes Benutzerkonto braucht passende Record-Einstellungen. Der Hinweis auf Record 1.9.2 am Seitenende von Connect 2.1.0 bezieht sich auf die bisherige Konfigurationsdatei. Record 2.1.1 verwendet dieselbe Datei. Wer nur aufnehmen möchte, kann jetzt speichern und den [Record-Knopf in T2med](t2med.md#record) einrichten.
4. Öffnen Sie für die Befundansicht **Befundwand**. Setzen Sie nur **An diesem Arbeitsplatz verwenden**. Wählen Sie **Über einen Server**, geben Sie `https://praxisserver.invalid:8445` ein und prüfen Sie die Verbindung. Speichern Sie.
5. Richten Sie in T2med [zwei getrennte Knöpfe](t2med.md) ein. Prüfen Sie mit einer Testakte, ob **Befundwand** die passenden Dokumente im Browser zeigt und **Record** die Aufnahme für dieselbe Person öffnet.

![Befundwand mit aktiver Arbeitsplatzrolle, Serveradresse auf Port 8445 und ausgeschalteter Dienstrolle](images/connect-befundwand.png)

Die Befundwand liest die Akte. Ein Arbeitsplatz, der ausschließlich die Befundwand über den Server nutzt, kommt mit Connect und Browser aus.

### Anmeldung mit SumUp, SMS und Datenpflege

Am Empfang sollen Zahlungen vorbereitet, Nachrichten verschickt und Stammdaten auf dem iPad überprüft werden. Dafür brauchen Sie weder Record noch einen Commander. Die Serverdienste für SumUp und Datenpflege laufen im Beispiel auf einem anderen Rechner.

**SumUp**

Aktivieren Sie nur den Arbeitsplatz. Tragen Sie die Serveradresse ein, beispielsweise `https://praxisserver.invalid:8446`, und wählen Sie **Verbindung prüfen**. Bei einer Bestandsinstallation kann der Port abweichen, zum Beispiel `7868`. Speichern Sie. Richten Sie Terminal, Zugang und Belegausgabe im SumUp-Modul ein. Wählen Sie für den ersten Aufruf den Simulationsbetrieb.

**SMS**

Aktivieren Sie den Schalter, kontrollieren Sie den Pfad zum lokalen Modulstarter und wählen Sie **Einrichtung prüfen**. Speichern Sie die Einstellung. Das gilt auch bei zentralem Versand. Versandweg und Anbieter richten Sie in SMS ein. Verwenden Sie für den ersten Test einen simulierten Anbieter.

**Datenpflege**

Aktivieren Sie nur den Arbeitsplatz. Richten Sie die Geräte wie im nächsten Abschnitt ein und testen Sie anschließend jedes einzeln.

### iPads zuordnen und koppeln

**Sehen Sie das Feld „Arbeitsplatzkennung“?** Folgen Sie den Schritten für Connect 2.1. Sehen Sie stattdessen **iPads der Praxis**, wechseln Sie zur [gemeinsamen Geräteliste](#vorschau-auf-connect-22-mit-datenpflege-11).

#### Connect 2.1 mit Datenpflege 1.0.2

In der Anmeldung liegen zwei iPads. Mit dem normalen T2med-Knopf möchten Sie das linke Gerät ansprechen. Ein zweiter Knopf soll das rechte Gerät auswählen.

1. Lassen Sie am Datenpflege-Server den Arbeitsplatz und beide iPads freigeben. Richten Sie am Arbeitsplatz die zugehörige [Schlüsseldatei `datenpflege.key`](installation.md#datenpflege-102) ein. Auf das iPad gehört bei Bedarf nur das geprüfte öffentliche CA-Zertifikat.
2. Aktivieren Sie unter **Datenpflege** die Option **An diesem Arbeitsplatz verwenden**. Tragen Sie die HTTPS-Adresse des Servers und die vom Server vergebene **Arbeitsplatzkennung** ein. Im Bild heißt dieser Platz `empfang-1`.
3. Wählen Sie für jedes Gerät **iPad hinzufügen**. Tragen Sie die Kennung vom Server ein. Vergeben Sie lokal eine eindeutige Nummer von 1 bis 999. Im Beispiel erhält `ipad-links` die Nummer **1** und `ipad-rechts` die Nummer **2**. Die Bezeichnung ist frei wählbar.
4. Wählen Sie als **Standardgerät** den Eintrag **1 · Empfang links**. Prüfen Sie mit **Verbindung prüfen** die Verbindung, den Schlüssel und die Gerätefreigaben. Speichern Sie vor dem Koppeln.

   ![Connect 2.1 mit Arbeitsplatzkennung empfang-1, zwei iPads und Empfang links als Standardgerät](images/connect-datenpflege.png)

5. Wählen Sie in der ersten Zeile **iPad koppeln**. Scannen Sie den QR-Code mit dem linken iPad oder öffnen Sie die angezeigte Adresse in Safari. Geben Sie dort den sechsstelligen Einmalcode ein. Warten Sie auf **iPad gekoppelt**. Wiederholen Sie den Vorgang in der zweiten Zeile mit dem rechten iPad.
6. Lassen Sie auf beiden iPads die Bildanzeige geöffnet. Testen Sie die [beiden T2med-Knöpfe](t2med.md#datenpflege) nacheinander mit einer Testakte. Ohne Nummer erscheint der Vorgang links, mit `&geraet=2` rechts. Hat der erste Aufruf die Kopplung geöffnet, drücken Sie den Knopf nach dem Koppeln erneut.

#### Vorschau auf Connect 2.2 mit Datenpflege 1.1

Aktualisieren Sie zuerst den Datenpflege-Server auf 1.1, dann Connect auf 2.2. Die gemeinsame Liste ersetzt die Einrichtung mit Arbeitsplatzkennung und `datenpflege.key`. Connect 2.2 kann die Liste von einem älteren Server nicht abrufen.

**Wer darf Geräte verwalten?** Ohne Zugriffsbeschränkung kann jeder Rechner, der den Dienst erreicht, ohne Verwaltungs-PIN iPads für die gesamte Praxis hinzufügen oder löschen. Beschränken Sie den Zugriff am Server auf die vorgesehenen Arbeitsplätze. Im Linux-Installer 2.1.5 ist die IP-Beschränkung bei einer Neueinrichtung ausgeschaltet. Wählen Sie unter **Einstellungen ändern → Datenpflege** die Beschränkung aus, tragen Sie die zugelassenen Adressen oder Netze ein und prüfen Sie den Plan. Der Einmalcode zum Koppeln bleibt erforderlich.

1. Aktivieren Sie **An diesem Arbeitsplatz verwenden**. Tragen Sie die HTTPS-Adresse des Datenpflege-Servers ein, etwa `https://praxisserver.invalid:8444`. Prüfen Sie die Verbindung und speichern Sie die Einstellungen.
2. Unter **iPads der Praxis** sehen Sie die Geräte dieses Servers. Über **Aktualisieren** laden Sie Änderungen anderer Arbeitsplätze. Bei einem vorhandenen iPad wählen Sie **iPad koppeln**, falls es noch nicht gekoppelt ist.
3. Für ein neues Gerät wählen Sie **iPad hinzufügen**. Geben Sie einen Namen und bei Bedarf eine freie Nummer von 1 bis 999 ein. Ein leeres Nummernfeld lässt den Server die Nummer vergeben. **Anlegen und koppeln** legt das Gerät sofort für die Praxis an und öffnet die Kopplung.
4. Scannen Sie mit dem gewählten iPad den QR-Code oder öffnen Sie die angezeigte Adresse in Safari. Geben Sie den sechsstelligen Einmalcode auf dem iPad ein. **Neuen Code erzeugen** ersetzt den bisherigen Code. **Abbrechen** verwirft den Code und lässt das Gerät in der Liste.
5. Unter **Standardgerät an diesem Arbeitsplatz** wählen Sie das iPad aus, das ohne Nummer starten soll. Klicken Sie auf **Speichern**. Diese Auswahl gilt nur für den aktuellen Rechner.
6. Lassen Sie die Bildanzeige auf dem iPad geöffnet. Wenn sich der Kopplungsdialog aus T2med geöffnet hat, starten Sie die Datenpflege nach dem Koppeln erneut aus T2med.

![Gemeinsame Liste mit zwei gekoppelten iPads und dem lokalen Standardgerät Empfang rechts](images/connect-2.2-datenpflege.png)

Der [T2med-Aufruf](t2med.md#datenpflege) mit `&geraet=2` verwendet zuerst eine bestehende lokale Zuordnung für Nummer 2. Andernfalls gilt die Nummer der Praxis. Mit **Zuordnung aufheben** und **Speichern** geben Sie eine bisherige lokale Nummer ausdrücklich für die zentrale Zuweisung frei. Ohne Auswahl und ohne lokale Zuordnung startet automatisch nur ein einzelnes, eindeutig vorhandenes iPad.

**Löschen wirkt sofort praxisweit.** Prüfen Sie Name, Nummer und Kennung und bestätigen Sie die Rückfrage. Alle Arbeitsplätze verlieren dieses iPad und die Kopplung endet. Ein belegtes Gerät lässt sich erst nach Abschluss des Vorgangs löschen. Hat sich die Kopplung zwischenzeitlich geändert, lädt Connect die Liste neu und verlangt eine neue Bestätigung. **Verwerfen** setzt nur ungespeicherte lokale Einstellungen zurück. Es macht keine Änderung an der Praxisliste rückgängig.

### Praxisserver ohne Arbeitsplatz

Ein Linux-Server stellt die Befundwand für drei Arztzimmer bereit. Auf dem Server selbst arbeitet niemand in T2med.

1. Installieren Sie den Befundwand-Dienst auf dem Server. Prüfen Sie **dort** die Verbindung zu FHIR und CDN sowie beide Zertifikate.
2. Öffnen Sie in Connect **Befundwand**. Setzen Sie nur **Dienst auf diesem Rechner freigeben**. Prüfen Sie die Diensteinrichtung, speichern Sie und kontrollieren Sie in der Modulverwaltung den laufenden Dienst.
3. Aktivieren Sie in jedem Arztzimmer nur **An diesem Arbeitsplatz verwenden** und tragen Sie dieselbe erreichbare Adresse des Befundwand-Servers ein. Prüfen Sie den Aufruf aus einer Testakte an jedem Platz.

Wenn nur ein Arbeitsplatz ausfällt, beginnen Sie dort mit der Serveradresse und der Zertifikatsprüfung. Sind alle drei betroffen, prüfen Sie zuerst den Dienst und dessen T2med-Verbindung.

### Arbeitsplatz und OCR-Dienst auf demselben Rechner

Auf einem Linux-Rechner läuft der OCR-Dienst für das Team. An diesem Rechner werden auch Dokumente aus T2med geöffnet. Setzen Sie im Modul **OCR** beide Häkchen. Wählen Sie für den Arbeitsplatz **Über einen Server** und geben Sie die erreichbare Adresse des eigenen Dienstes ein, etwa `https://praxisserver.invalid:8443`.

![OCR mit beiden Rollen, Serveradresse auf Port 8443 und beispielhafter Linux-Kontobindung](images/connect-ocr-rollen.png)

Wählen Sie nacheinander **Verbindung prüfen** und **Diensteinrichtung prüfen**. Speichern Sie und öffnen Sie OCR mit einer Testakte. Bei einer Neuinstallation ist das Schreiben mit Einzelbestätigung voreingestellt. Für einen reinen Lesetest beenden Sie den Vorgang vor der Bestätigung. Über die Schreibberechtigung entscheidet die OCR-Einrichtung.

**Mac mit separater OCR-App (Vorschau).** Wenn auf einem unterstützten Mac nur die lokale OCR-App installiert ist, wählen Sie **An diesem Arbeitsplatz verwenden → Lokales Programm** und prüfen den Starter. Das zweite Häkchen bleibt frei.

## Fehlerhilfe

| Beobachtung | Nächster Schritt |
| --- | --- |
| Der T2med-Knopf öffnet das falsche Modul oder einen alten Starter. | [Vorlage und Aktion](t2med.md) vergleichen. Das Betriebssystem muss `kienzledoku://` mit Connect öffnen. Bei einem Aufruf ohne Aktion ist Record das Standardmodul. |
| „Die T2med-Adresse des Aufrufs ist nicht freigegeben.“ | Die von T2med gemeldete FHIR-Adresse mit dem Ziel vergleichen. Bei einem bestätigten Zweitnamen [zusätzliche Aufrufadresse](#t2med-verbindung) prüfen, bei Serverbetrieb auch auf dem Server. |
| „Nur der Dienst“ oder „Modul … ist deaktiviert“ | Auf dem Rechner mit dem T2med-Knopf den Arbeitsplatz bzw. den Schalter für Record oder SMS aktivieren und speichern. |
| Record meldet ein abweichendes Ziel oder Zertifikat. | Im betroffenen Benutzerkonto **Über Connect**, FHIR-Ziel und CA-Dateipfad abgleichen. Auch wenn Record eine Ausnahme für das Zertifikat zulässt, prüft Connect es weiterhin. |
| Ein lokaler Starter fehlt. | Modulverwaltung öffnen und Installation sowie Pfad zum Starter prüfen. Das Aktivieren in Connect installiert keine Programmdatei. |
| Die Prüfung des Zertifikats ist nicht mehr aktuell. | Connect lässt für die Freigabe fünf Minuten Zeit. Wählen Sie erneut **Verbindung prüfen** und gleichen Sie den Fingerabdruck nochmals ab. |
| FHIR ist erreichbar, CDN ist gesperrt. | Den separat geprüften CDN-Port und sein Zertifikat kontrollieren. Die Freigabe für FHIR gilt nur für dessen Anschluss. |
| „Gesperrt · Zertifikat geändert“ oder Warnung im Browser | [Zertifikatswechsel prüfen](#zertifikate-prüfen-und-erneuern). Bei einer Browserwarnung zusätzlich den Servernamen und die im Browser vertrauenswürdige CA prüfen lassen. |
| „Der Arbeitsplatz ist für dieses iPad nicht freigeschaltet.“ | In Connect 2.1 die Arbeitsplatzkennung und die iPad-Kennung mit den Freigaben am Server abgleichen. Prüfen, ob die Schlüsseldatei zu diesem Arbeitsplatz gehört. |
| Die iPad-Liste ist nicht verfügbar. | Serveradresse und Zertifikat prüfen. Die gemeinsame Liste setzt Datenpflege 1.1 und Connect 2.2 voraus. |
| Das Standardgerät wurde gelöscht. | Wählen Sie unter **iPads der Praxis** ein neues Standardgerät und speichern Sie die Auswahl. Eine wiedervergebene Nummer ersetzt ein gespeichertes Gerät nicht. |
| Das iPad ist belegt oder nicht bereit. | Den offenen Vorgang erst abschließen. Gerätezuordnung und geöffnete Bildanzeige prüfen. |
| „Die Konfiguration wurde inzwischen geändert.“ | **Neu laden** übernimmt die neuere Fassung. Vergleichen Sie die Werte und tragen Sie nur noch fehlende Änderungen ein. |
| Speichern scheitert oder die Sitzung ist abgelaufen. | Andere Bearbeitungen beenden. Fehlen Ihnen Schreibrechte, lassen Sie die Praxis-IT die Änderungen speichern. Bei Zeitablauf Connect neu öffnen. |

[Zurück zur Modulauswahl](#welche-häkchen-brauche-ich) · [T2med-Aufrufe](t2med.md) · [Technische Referenz und Umstieg von Connect 2.0](technik.md#umstieg-von-connect-20)
