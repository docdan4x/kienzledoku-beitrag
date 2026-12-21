# T2med-Knöpfe für die sechs Module

[Zur Übersicht](../README.md) · [Connect einrichten](connect.md) · [Aktivierung mit Bildern](../README.md#t2med-einrichten-und-verwenden)

**KienzleDoku 1.9.2** unterstützt nur den [Record-Knopf mit `://record?`](#record). Verwenden Sie für diese Version die erste Vorlage unten.

**Connect 2.1 und 2.2** unterstützen alle sechs Module. Einmal den Produktcode `kienzledoku` aktivieren, dann für jede gewünschte Funktion einen eigenen Knopf anlegen. Alle Knöpfe öffnen **KienzleDoku Connect**. Die Auswahl des Moduls erfolgt über den Zusatz `aktion`. Der Arbeitsplatz muss in Connect für dieses Modul freigeschaltet sein.

## Einen Knopf anlegen

1. Öffnen Sie in T2med **Drittanbieter-Zugriffe verwalten**. Bearbeiten Sie **Dr. Thomas Kienzle - KienzleDoku** über das Stiftsymbol. Fehlt der Eintrag, folgen Sie der [Bildanleitung](../README.md#t2med-einrichten-und-verwenden).
2. Prüfen Sie den vorhandenen Standardaufruf. Für einen weiteren Knopf legen Sie eine **neue URL** an. Behalten Sie den bereits funktionierenden Record-Eintrag bei.
3. Übernehmen Sie die vollständige Zeile für das gewünschte Modul und geben Sie eine gut erkennbare Bezeichnung ein. Speichern Sie die URL und anschließend den Drittanbieterzugriff jeweils mit dem Häkchen.
4. Richten Sie einen Knopf in der Menüleiste ein. Ordnen Sie ihm den soeben gespeicherten Eintrag zu. Testen Sie ihn in einer eigens angelegten Testakte.

**Die Platzhalter bleiben stehen.** T2med setzt die Werte beim Öffnen der Akte ein. Kopieren Sie die [passende Vorlage](#vorlagen-zum-kopieren) vollständig. Ein bereits ausgeführter Link enthält vertrauliche Daten und gehört weder in eine neue Vorlage noch in einen Fehlerbericht.

## Vorlagen zum Kopieren

Jede Vorlage ist **eine Zeile**. Alle drei Platzhalter benötigen das Dollarzeichen direkt vor der öffnenden Klammer. Prüfen Sie auch bereits gespeicherte URLs auf `${kontextId}`, `${fhirBasisUrl}` und `${oAuthToken}`. Fehlt ein Dollarzeichen, korrigieren Sie die URL in T2med und speichern Sie den Eintrag erneut.

### Record

**Für 1.9.2 und neuere Ausgaben** verwenden Sie die Record-Vorlage des Installers. Der Knopf kann zum Beispiel **Gespräch aufnehmen** heißen. Verwenden Sie diese Vorlage ausschließlich für Record. Ein Aufruf mit `://record?` und einer anderen Aktion wird als widersprüchlich abgelehnt.

```text
kienzledoku://record?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}
```

**Ab Connect 2.1** öffnet auch der Aufruf ohne `aktion` das Modul Record. Für die anderen Module verwenden Sie die jeweilige vollständige Vorlage weiter unten.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}
```

### OCR

**OCR** öffnet die Dokumentenerkennung. Prüfen Sie bei einem Lesetest die angezeigte Akte und beenden Sie den Vorgang vor einer Übernahme.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=ocr
```

### Befundwand

**Befundwand** zeigt vorhandene Befunde der geöffneten Akte an.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=befundwand
```

### SumUp

Öffnen Sie **SumUp** für den ersten Test im Simulationsbetrieb. Prüfen Sie die Zuordnung zur Testakte, ohne eine Zahlung auszulösen.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=sumup
```

### SMS

**SMS** startet den lokalen SMS-Starter. Prüfen Sie den Empfänger und verwenden Sie beim Test einen simulierten Versandweg.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=sms
```

### Datenpflege

**Datenpflege** ruft das [Standardgerät dieses Arbeitsplatzes](connect.md#ipads-zuordnen-und-koppeln) auf.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=datenpflege
```

**Datenpflege rechts** wählt im Beispiel gezielt das iPad mit der Nummer 2. In Connect 2.1 muss diese Nummer am Arbeitsplatz eingerichtet sein. Connect 2.2 verwendet die gemeinsame Nummer aus Datenpflege 1.1, sofern für Nummer 2 keine ältere lokale Zuordnung vorliegt. Verweist die lokale Zuordnung auf ein inzwischen gelöschtes iPad, bricht der Start ab. Verwenden Sie `geraet` ausschließlich für Datenpflege.

```text
kienzledoku://?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}&aktion=datenpflege&geraet=2
```

## Wenn der Aufruf scheitert

- **Es öffnet sich Record.** Prüfen Sie, ob der Knopf der richtigen URL zugewiesen ist und `&aktion=…` in der gespeicherten Zeile steht.
- **Ungültiger oder widersprüchlicher Aufruf.** Prüfen Sie, ob jedes Feld genau einmal vorkommt, die Platzhalter von T2med ersetzt werden und keine Leerzeichen oder Zeilenumbrüche in der URL stehen.
- **Die FHIR-Adresse ist nicht freigegeben.** Vergleichen Sie die T2med-Adresse mit den [Verbindungsangaben in Connect](connect.md#t2med-verbindung). Bei einem Servermodul auch den Server prüfen.
- **Die Kopplung öffnet sich.** Koppeln Sie das iPad, warten Sie auf die Bestätigung und drücken Sie den T2med-Knopf erneut.

[Weitere Connect-Fehler](connect.md#fehlerhilfe) · [Record bedienen](bedienung.md)
