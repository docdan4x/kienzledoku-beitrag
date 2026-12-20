# Sicherheit

## Versionsstand

Die [Downloadübersicht](README.md#download-und-installation) nennt die veröffentlichten Versionen je Betriebssystem und verlinkt die Prüfsummen. Record, Connect und die übrigen Module können unterschiedliche Versionsnummern haben. Vergleichen Sie die installierten Versionen mit den Angaben im jeweiligen [Release](https://github.com/thomaskien/kienzledoku/releases).

Beachten Sie vor dem Einsatz die [Sicherheitsgrenzen](README.md#sicherheitsgrenzen), die [technischen Grenzen](docs/technik.md#technische-grenzen) und die [Hinweise zu Zertifikaten in Connect](docs/connect.md#zertifikate-prüfen-und-erneuern).

## Schwachstellen vertraulich melden

Bitte melden Sie Sicherheitsprobleme **vertraulich**. Nutzen Sie die private Schwachstellenmeldung im Bereich **Security** des GitHub-Repositorys. Falls dieser Meldeweg noch nicht aktiviert ist, kontaktieren Sie den Repository-Betreiber zunächst privat. Veröffentlichen Sie keine technischen Details in einem öffentlichen Issue.

Diese Angaben helfen bei der Prüfung einer Meldung.

- betroffenes Modul mit Versionsnummer, Connect-Version, Betriebssystem und Desktop-Version
- nachvollziehbare Schritte oder ein minimaler Testfall
- erwartetes und tatsächliches Verhalten
- mögliche Auswirkungen
- vorgeschlagene Abhilfe, falls vorhanden

Keine echten Patienten-, OAuth-, API-Schlüssel-, FHIR- oder Praxisnetzdaten
übermitteln. Ersetzen Sie sensible Werte durch eindeutig erkennbare
Platzhalter. Geben Sie keine ausgefüllten T2med-Aufrufe, Connect-Sitzungsadressen,
Kopplungscodes oder `datenpflege.key` weiter. Laden Sie keine Originalaufnahmen, Transkripte oder unbereinigten
Diagnoseprotokolle hoch.

## Besonders sensible Bereiche

Änderungen in diesen Bereichen erfordern eine zusätzliche Prüfung.

- Connect-Freigaben für Arbeitsplätze und Dienste, Zertifikatsbindungen und iPad-Kopplung
- Deep-Link-Verarbeitung und OAuth-Token
- FHIR-Zielvalidierung, TLS-Konfiguration und HTTP-Header
- macOS-Schlüsselbund, Linux Secret Service und API-Schlüssel
- lokaler HTTP-Server und nativer WebKit-Container
- temporäre Audio-, Transkript- und LLM-Dateien
- Local-AI-Listen-Adresse, LaunchAgents und nicht authentifizierte Dienst-APIs
- festgeschriebene Modellrevisionen, Größen und Prüfsummen
- Linux-URL-Handler, Einzelsitzung und anonyme Deep-Link-Pipe
- root-eigener Linux-Fensterhelfer und eng zugeordnetes AppArmor-Profil für
  die WebKitGTK-Bubblewrap-Sandbox
- Linux-systemd-Dienste, ASR-Backend-Freigabe und Firewallregeln
- LLM-JSON-Validierung und atomare FHIR-Transaktion
- Protokollierung und Fehlermeldungen

## Veröffentlichung eines Fixes

Sicherheitskorrekturen sollen zunächst vertraulich vorbereitet, mit den
netzwerkfreien Tests und einem kontrollierten Integrationstest geprüft und erst
danach gemeinsam mit einer klaren Versionsangabe veröffentlicht werden. Eine
Meldung darf erst öffentlich werden, wenn betroffene Betreiber aktualisieren
können.
