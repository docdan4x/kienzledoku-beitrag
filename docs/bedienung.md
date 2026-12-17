# Aufnahme, Prüfung und Übernahme

[Zur Übersicht](../README.md) · [T2med einrichten](../README.md#t2med-einrichten-und-verwenden)

## Probediktat ohne T2med

Öffnen Sie KienzleDoku über das Anwendungsmenü oder am Mac über **Programme → KienzleDoku**. Speichern Sie in den Einstellungen die Adresse Ihres Commanders. Wählen Sie **Testpatient öffnen**, starten Sie die Aufnahme und stoppen Sie sie nach einem kurzen Diktat. Der Commander liefert Transkript und Dokumentationsentwurf für die fiktive Akte. Eine Übergabe an T2med ist in dieser Sitzung gesperrt.

## Aufnahme mit einer T2med-Akte

1. Patientenakte in T2med öffnen und KienzleDoku über den eingerichteten Knopf starten.
2. **Patientennamen prüfen.** Die Mikrofonaufnahme beginnt beim Aufruf.
3. Aufnahme stoppen. Transkript und Dokumentationsentwurf vollständig prüfen und bearbeiten.
4. Bei Bedarf **Aufnahme fortsetzen** oder das bearbeitete Sprechertranskript **neu zusammenfassen**.
5. Erst **In T2med übernehmen** schreibt die geprüfte Dokumentation in die Patientenakte.

Der Installer legt die Dokumentationsfelder fest: Anamnese, Befund, EKG,
Sonografie, Therapie, Prozedere und Notiz. Alternativ ist ein gemeinsamer
Freitext-Eintrag möglich. Ohne passende Gesprächsinformation bleibt ein Feld leer.

**Fenster schließen und verwerfen** verwirft die offene Arbeit. Aufnahme,
Transkript und Entwurf bleiben nur im Arbeitsspeicher; es gibt in diesem
Installerstand keine lokale Wiederherstellung. Nur technische Einstellungen
werden gespeichert. Ein zweiter Patientenaufruf ersetzt ein offenes Fenster nicht.

Bei unklarem Ausgang einer Übernahme zuerst in T2med prüfen, ob die Dokumentation
bereits vorhanden ist. Eine möglicherweise erfolgreiche Übertragung niemals
ungeprüft wiederholen.

## Mikrofon und Pegel

Während einer Aufnahme **Aufnahme-Einstellungen** öffnen. Der Eingangspegel zeigt
das ungefilterte Mikrofonsignal; ein Ausschlag kann daher auch unterhalb der
Stilleschwelle sichtbar sein.

Bitte die Stilleschwelle so einstellen, dass auch leise Sprache erkannt wird.
Eine zu empfindliche Einstellung kann Halluzinationen bei der Texterkennung
begünstigen – also Text, der gar nicht gesprochen wurde. Die Schwelle soll über
dem Hintergrundpegel und unter leiser Sprache liegen; −60 dBFS ist empfindlicher
als −40 dBFS. VAD prüft zusätzlich auf Sprache. Die Stilleschwelle bleibt auch
bei ausgeschaltetem VAD wirksam.

![Stilleschwelle und Eingangspegel](images/pegel.png)

Vorgabe bei Erstinstallation: VAD an, −50 dBFS. Änderungen gelten für die kommende
Verarbeitung und werden für diesen Client gespeichert. Die Mikrofonlautstärke
wird dadurch nicht verändert. Kurze Randbereiche schützen Wortanfänge und -enden;
Pausen bleiben zeitlich erhalten.

## Mehrsprachige Gespräche

In der Titelleiste schaltet **Mehrsprachig** (Globus) die Spracherkennung
für das aktuelle Fenster um. Die Änderung wirkt ab dem nächsten verarbeiteten
Audioblock. **Einstellungen** legt den Startwert für neue Fenster fest.
Bei der Erstinstallation ist er aus. Bei einem älteren Commander ohne
mehrsprachigen Prompt bleibt Record im deutschen Modus und blendet den Schalter aus.

Unter **Aufnahme-Einstellungen** lässt sich während der Aufnahme die **VAD-Pause**
zwischen 0,2 und 3 Sekunden einstellen. Record merkt sich beide Werte getrennt.
Bei Deutsch sind 2 Sekunden voreingestellt, bei Mehrsprachig 0,5 Sekunden.
Kürzere Pausen helfen, wenn Frage und Antwort in verschiedenen Sprachen erfolgen.

Whisper schreibt erkannte Abschnitte in der Originalsprache mit. Für kurze
Antworten unter zwei Sekunden prüft Record neben Deutsch auch Englisch,
Französisch, Italienisch, Spanisch, Polnisch, Rumänisch, Russisch, Ukrainisch,
Türkisch und Arabisch. Für längere Abschnitte kommen weitere Whisper-Sprachen
hinzu. Bei Unsicherheit bevorzugt Record Deutsch.

Sobald das Gespräch einen mehrsprachig transkribierten Abschnitt enthält,
verwendet Commander für den Gesamttext und erneute Zusammenfassungen den
mehrsprachigen Prompt. Die Voreinstellung verlangt eine deutsche Dokumentation.
Das Ausschalten des Globus stellt neue Audioabschnitte wieder auf Deutsch.

- Mehrsprachige Entwürfe nur von jemandem prüfen lassen, der die Sprache des
  Patienten versteht. Nur so lässt sich die Übersetzung mit dem Wortlaut im
  Transkript vergleichen.
- Übersetzte Angaben besonders genau prüfen, vor allem Dosierungen, Verneinungen
  und Zeitangaben. Das Transkript zeigt den Wortlaut in der Originalsprache.
- Dosierungen mit Einheit aussprechen lassen oder auf Deutsch mit Einheit wiederholen.
  Aus „vierhundert zweimal täglich“ macht Whisper leicht „402-mal täglich“, auch auf
  Deutsch. Mit „vierhundert Milligramm zweimal täglich“ passierte das im Test nicht.
- Arabisch erkennt Whisper deutlich schlechter als die übrigen Sprachen. Auf einen
  solchen Entwurf nicht verlassen.
- Nach einer Frage etwa eine halbe Sekunde Pause lassen und **Sprache erkennen (VAD)**
  eingeschaltet lassen. Sonst landen Frage und Antwort in einem Abschnitt, der nur
  einer Sprache zugeordnet wird.
- Einzelne Wörter wie „Ja“ oder „Nein“ lassen sich keiner Sprache sicher zuordnen und
  können falsch im Transkript stehen. Wichtige Antworten auf Deutsch wiederholen.
- Erkennt ein älterer Spracherkennungsdienst die Umschaltung trotz aktuellem
  Commander nicht, zeigt Record eine Warnung. Vor einer erneuten Zusammenfassung
  das erhaltene Transkript prüfen.

## Längere Gespräche

Ein Aufnahmeabschnitt ist auf zwei Stunden begrenzt und wird dann abgeschlossen.
Anschließend kann die Aufnahme fortgesetzt werden. Der Speicherbedarf hängt von
Länge, Hardware und Modellen ab; eine zweistündige Verarbeitung wurde nicht auf
jeder Plattform praktisch geprüft. Erkannter Text bleibt bei fehlgeschlagener
Sprecherzuordnung im offenen Fenster bearbeitbar.

Beim Fortsetzen erscheint eine Abschnittsmarkierung; Sprecherkennungen können
sich zwischen Abschnitten unterscheiden. Die Markierung wird nicht als
medizinischer Befund übernommen.

[Erstvorstellung KienzleDoku](https://www.youtube.com/watch?v=6l1U047NSwg)
· [Technik und Fehlerhilfe](technik.md)
