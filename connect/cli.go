package main

import (
	"errors"
	"fmt"
	"io"
	"os"
)

func run(path string, args []string, input io.Reader, out io.Writer) error {
	if len(args) == 0 {
		args = []string{"--settings"}
	}
	opt := args[0]
	if opt == "--admin-save" {
		if len(args) != 1 || !adminWriterAllowed(path) {
			return errAdminInput
		}
		return receiveCommit(path, input, out)
	}
	if len(args) == 1 && opt == "--suite-certificates" {
		return suiteCertificates(path, input, out)
	}
	if len(args) == 1 && (opt == "--suite-plan" || opt == "--suite-apply") {
		return suiteRoles(path, opt == "--suite-apply", input, out)
	}
	if len(args) == 1 && (opt == "--plan-roles" || opt == "--apply-roles") {
		return manageRoles(path, opt, input, out)
	}
	if len(args) == 1 {
		switch opt {
		case "--version":
			fmt.Fprintln(out, "KienzleDoku Connect "+version)
			return nil
		case "--ocr-version":
			fmt.Fprintln(out, "1")
			return nil
		case "--config-path":
			fmt.Fprintln(out, path)
			return nil
		case "--help", "-h":
			fmt.Fprintln(out, `KienzleDoku Connect 2.2
  --settings           Einstellungen im Browser öffnen
  --settings-headless  Lokale Browseradresse für einen SSH-Tunnel ausgeben
  --init               Systemdatei mit deaktivierten Modulen anlegen
  --import-record      Aus Record 1.9.2 erstmals einrichten
  --config-path        Pfad der Systemdatei
  --check | --list     Einstellungen prüfen oder Module anzeigen
  --enable MODUL [ROLLE] | --disable MODUL [ROLLE]
  --check-role MODUL ROLLE    Freigabe prüfen (workstation oder service)
  --suite-certificates  FHIR und CDN für die Installation prüfen
  --suite-plan | --suite-apply  Gemeinsamer Installer (JSON über stdin)
  --plan-roles | --apply-roles   Rollenänderungen als JSON über stdin
  --test MODUL [ROLLE] Einrichtung oder TLS testen (auch t2med und cdn)
  --deep-link-stdin    T2med-Aufruf aus der Standardeingabe
  serve-stdio          Record-Sitzung
  serve-MODUL-stdio    Modulsitzung für lokale Dienste`)
			return nil
		case "--settings":
			return settings(path, nil)
		case "--settings-headless":
			return settings(path, out)
		case "--init", "--import-record":
			c := defaults()
			if opt == "--import-record" {
				var err error
				c, err = fromRecord()
				if err != nil {
					return err
				}
			}
			if _, err := saveConfig(path, "", c); err != nil {
				return err
			}
			fmt.Fprintln(out, "Systemkonfiguration angelegt.", path)
			return nil
		}
		if proxyModule(proxyMode(opt)) != "" {
			return serveAt(path, proxyMode(opt), input, out)
		}
	}
	s, err := readSnapshot(path)
	if err != nil {
		return err
	}
	if s.Revision == "" {
		return errMissing
	}
	c := s.Config
	if len(args) == 2 || len(args) == 3 {
		id := args[1]
		role := ""
		if len(args) == 3 {
			role = args[2]
			if role != serviceRoleName && role != workstationRole {
				return errLink
			}
		}
		m, known := c.Modules[id]
		if opt == "--check-role" && known {
			return m.checkRole(id, role)
		}
		if opt == "--test" {
			var msg string
			var e error
			switch role {
			case serviceRoleName:
				msg, e = testService(id, c, true)
			case workstationRole:
				if err := m.checkRole(id, role); err != nil {
					return err
				}
				msg, e = testModule(id, c)
			default:
				msg, e = testModule(id, c)
			}
			if e == nil {
				fmt.Fprintln(out, msg)
			}
			return e
		}
		if known && (opt == "--enable" || opt == "--disable") {
			if role == "" && m.Service != nil {
				if m.legacyService && !m.Enabled {
					role = serviceRoleName
				} else if m.Service.Enabled && m.Enabled {
					return errors.New("Beide Rollen sind aktiv. Bitte workstation oder service angeben.")
				} else if m.Service.Enabled {
					role = serviceRoleName
				}
			}
			if role == serviceRoleName {
				if m.Service == nil {
					return errors.New("Dieses Modul unterstützt keine Dienstrolle.")
				}
				m.Service.Enabled = opt == "--enable"
			} else {
				m.Enabled = opt == "--enable"
			}
			m.forceRoles = len(args) == 3
			c.Modules[id] = m
			_, e := saveConfig(path, s.Revision, c)
			return e
		}
	}
	if len(args) != 1 {
		return errLink
	}
	switch opt {
	case "--check":
		fmt.Fprintln(out, "Konfiguration gültig.", path)
		return nil
	case "--list":
		for _, id := range moduleIDs {
			m := c.Modules[id]
			state := "aus"
			if m.Enabled {
				state = "aktiv"
			}
			if m.Service != nil {
				service := "aus"
				if m.Service.Enabled {
					service = "aktiv"
				}
				fmt.Fprintf(out, "%-14s Arbeitsplatz: %s (%s)  Dienst: %s\n", id, state, m.Mode, service)
			} else {
				fmt.Fprintf(out, "%-14s %-6s %s\n", id, state, m.Mode)
			}
		}
		return nil
	case "--deep-link-stdin":
		opt, err = readLaunchURL(input)
		if err != nil {
			return errLink
		}
	}
	return dispatch(c, opt)
}

func main() {
	adminEntry()
	if len(os.Args) == 1 && desktopMain() {
		return
	}
	err := run(systemPath(), os.Args[1:], os.Stdin, os.Stdout)
	if err != nil {
		reportError(err.Error())
		if errors.Is(err, errMissing) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}
