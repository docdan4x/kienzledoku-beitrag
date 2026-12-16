# Commander als lokale OpenAI-kompatible Schnittstelle

Die Basis-URL für eine Anwendung im Praxisnetz lautet beispielsweise
`http://10.0.83.140:8185/universal/v1`. Für einen lokalen Test auf demselben
Rechner eignet sich `http://127.0.0.1:8185/universal/v1`. Die Anwendung muss
eine eigene Basis-URL und Chat Completions unterstützen.

**Der Universalzugang ist standardmäßig aktiv.** Er verwendet denselben
Port, dieselbe Netzwerkfreigabe und dasselbe optionale Bearer-Token wie
Record. Bei aktivem Schutz trägt man in der Anwendung das Commander-Token
als API-Key ein. Das Token gilt für den gesamten Commander. Ohne Schutz
können alle Geräte, die den Commander erreichen, Aufträge senden. Verlangt
ein Client in diesem Fall einen Schlüssel, genügt ein Platzhalter.
HTTP selbst verschlüsselt die Übertragung nicht.

## Freier Chat, Übersetzung und Klassifikation

| Methode und Pfad relativ zur Basis-URL | Funktion |
| --- | --- |
| `GET /models` | Verfügbare LLMs wie in Record. Das voreingestellte Modell steht zuerst. |
| `POST /chat/completions` | Eigene Textnachrichten mit optionalem Systemprompt, wahlweise als Stream. |
| `POST /audio/transcriptions` | Transkription mit dem am Commander eingerichteten Whisper-Modell. |

Dieses Beispiel nutzt das OpenAI-Python-SDK und einen lokal konfigurierten
Commander. Vor der ersten Anfrage die lokale Basis-URL prüfen.

```python
import os
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:8185/universal/v1",
    api_key=os.environ.get("KIENZLEDOKU_COMMANDER_TOKEN") or "local",
)
model = client.models.list().data[0].id
answer = client.chat.completions.create(
    model=model,
    messages=[
        {"role": "system", "content": "Übersetze ins Englische. Gib nur die Übersetzung aus."},
        {"role": "user", "content": "Das Gespräch beginnt um zehn Uhr."},
    ],
    temperature=0,
)
print(answer.choices[0].message.content)
```

Der Commander gibt die Nachrichten ohne Dokumentationsprompt und ohne die
Feldvorgaben von Record weiter. Eine Freigabe mit `recording_finalized`
entfällt hier. Die bestehenden Endpunkte `/v1/chat/completions` und
`/v1/documentation/extract` behalten ihren Dokumentationsvertrag.

Für eine Klassifikation den Dokumenttext als Nutzernachricht senden.
Die Systemnachricht kann die Kategorien festlegen. `response_format` kann
`text`, `json_object` oder `json_schema` anfordern. Beispiel für das
Schema einer Antwort mit genau einer Kategorie:

```json
{
  "type": "json_schema",
  "json_schema": {
    "name": "dokument",
    "strict": true,
    "schema": {
      "type": "object",
      "properties": {
        "typ": {"type": "string", "enum": ["Brief", "Rechnung", "Sonstiges"]}
      },
      "required": ["typ"],
      "additionalProperties": false
    }
  }
}
```

Der Commander reicht das Schema an das Backend weiter. Die Unterstützung
hängt vom Backend ab. Die aufrufende Anwendung muss das Ergebnis vor der
Weiterverarbeitung auf Vollständigkeit, Schema und Inhalt prüfen.
Externe Schemaverweise sind ausgeschlossen.

## Funktionsumfang und Grenzen

- Textnachrichten mit den Rollen `system`, `user` und `assistant`, bis zu 256
  Nachrichten einschließlich einer Nutzernachricht. Pro Anfrage eine Antwort.
  Möglich sind unter anderem `temperature`, `top_p`, `seed` und `max_tokens`
  bzw. `max_completion_tokens`. Standard sind 1600 Ausgabetokens.
- `stream=true` liefert Server-Sent Events. Nach der ersten Ausgabe beginnt
  der Commander bei Fehlern keine zweite Antwort. Unterbrochene Streams verwerfen.
- Das Feld `model` nimmt eine gemeldete Modell-ID oder ein freigegebenes
  Qualitätsprofil an. Bei einer Ersatzwahl liefert die Antwort das verwendete
  Modell. Wartende Record-Aufträge haben Vorrang. Bereits laufende Anfragen
  können Record weiterhin verzögern. Bei einer exklusiven Benchmark-Sitzung
  bleibt der reguläre Betrieb gesperrt.
- WAV-Uploads per Multipart mit `model=whisper-1` und `file`. Das ist ein
  Alias für den installierten Whisper-Dienst. PCM mit 16 Bit, 16 kHz, Mono,
  bis 25 MiB. `language` ist optional, beispielsweise `de` oder `fr`. Ohne
  Vorgabe erkennt Whisper die Sprache selbst. `response_format` unterstützt
  `json` und `text`.
- Diese Schnittstelle unterstützt einen Teil der OpenAI-API. Responses API,
  Tool-Aufrufe, Bilder, PDF-Uploads und Embeddings sind nicht enthalten.
  Bei verteiltem LLM-Betrieb benötigen beide Commander den Universalzugang.
