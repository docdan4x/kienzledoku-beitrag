import Cocoa

// Packaging checks cover the signed resources as well as the executable. Unix
// modes are not covered by CodeResources, so check the two shared PHP files too.
func smsReadable(_ app:URL)->Bool {
    for name in ["telepraxis-sms-worker.php","telepraxis-sms-queue.php"] {
        let path=app.appendingPathComponent("Contents/Resources/vendor/"+name)
        guard path.resolvingSymlinksInPath().path == path.path,
              let attr=try? fm.attributesOfItem(atPath:path.path),
              attr[.type] as? FileAttributeType == .typeRegular,
              (attr[.posixPermissions] as? NSNumber)?.intValue == 0o644 else {return false}
    }
    return true
}
func matches(_ id:String,_ p:Package)->Bool {
    guard id != "sms" || smsReadable(p.dest),
          let binary=try? Data(contentsOf:p.bin,options:.mappedIfSafe),digest(binary)==p.binary,
          let resources=try? Data(contentsOf:p.dest.appendingPathComponent("Contents/_CodeSignature/CodeResources"),options:.mappedIfSafe),
          digest(resources)==p.resources else {return false}
    return (try? verify(p.dest)) != nil
}
func commanderState()->Obj {
    let dir=profile.deletingLastPathComponent()
    let installed=exists(dir.appendingPathComponent("commander/config.toml"))
    var result:Obj=["installed":installed]
    if installed,let data=try? Data(contentsOf:dir.appendingPathComponent("installer.json")),
       let config=try? read(data),let port=config["listen_port"] as? Int,(1...65535).contains(port) {
        result["port"]=port
    }
    #if !SUITE_TEST
    if installed,let plist=NSDictionary(contentsOf:home.appendingPathComponent("Library/LaunchAgents/de.kienzledoku.commander.plist")),
       let wd=plist["WorkingDirectory"] as? String {
        let version=URL(fileURLWithPath:wd).lastPathComponent.components(separatedBy:"-")[0]
        if version.range(of:#"^[0-9]+(\.[0-9]+){1,2}$"#,options:.regularExpression) != nil {result["version"]=version}
    }
    #endif
    return result
}
let bins=["/opt/homebrew/bin/","/usr/local/bin/"]
let ocrTools=["opt/python@3.13/bin/python3.13","bin/ocrmypdf","bin/tesseract","bin/qpdf","bin/unpaper","bin/pdftoppm"]
func preflight(_ input:Obj,full:Bool=false)throws->[Obj] {
    var rows=[Obj]()
    func add(_ title:String,_ detail:String,_ level:String="ok") {
        rows.append(["title":title,"detail":detail,"level":level])
    }
    let modes=object(input,"selection")
    let ids=order.filter{ ["local","update"].contains(string(modes,$0)) || (full && exists(catalog[$0]!.dest)) }
    let writable=fm.isWritableFile(atPath:apps.path)
    add("Programme",writable ? "Schreibzugriff vorhanden":"Zum Ändern mit einem Administratorkonto anmelden.",writable ? "ok":"warn")
    let free=(try? fm.attributesOfFileSystem(forPath:apps.path)[.systemFreeSize] as? NSNumber)?.int64Value ?? 0
    let size=ids.compactMap{try? fm.attributesOfItem(atPath:catalog[$0]!.zip.path)[.size] as? NSNumber}.reduce(Int64(0)){$0+$1.int64Value}
    add("Freier Speicher",ByteCountFormatter.string(fromByteCount:free,countStyle:.file)+" · Modelle prüft der Commander-Assistent.",free > size*3 ? "ok":"warn")
    if !Set(ids).isDisjoint(with:["record","sms","befundwand","diktat"]) || exists(commander) {
        let ok=python != nil
        add("CPython 3.12",python ?? "Fehlt. Installationswege finden Sie in der Anleitung.",ok ? "ok":"warn")
    }
    if ids.contains("sms") {
        let php=bins.map{$0+"php"}.first{fm.isExecutableFile(atPath:$0)}
        let ok=php.map{(try? run($0,["-r","exit(PHP_VERSION_ID>=80100 && !array_diff(['curl','openssl','mbstring','simplexml','pdo_sqlite'],array_map('strtolower',get_loaded_extensions())) ? 0 : 1);"])) != nil} ?? false
        add("SMS · lokaler Versand",ok ? "PHP und Erweiterungen vorhanden":"PHP ab 8.1 mit Erweiterungen prüfen. Für zentralen Versand hier optional.",ok ? "ok":"warn")
    }
    if ids.contains("befundwand") {
        let ok=bins.contains{fm.isExecutableFile(atPath:$0+"pdftoppm")}
        add("Befundwand · Poppler",ok ? "pdftoppm gefunden":"Poppler installieren oder den Praxisserver verwenden.",ok ? "ok":"warn")
    }
    if ids.contains("ocr") {
        let missing=ocrTools.filter{!fm.isExecutableFile(atPath:"/opt/homebrew/"+$0)}
        add("OCR",!silicon ? "Lokale OCR erfordert Apple Silicon.":missing.isEmpty ? "Werkzeuge gefunden":"Fehlt in /opt/homebrew/ · "+missing.joined(separator:", "),silicon && missing.isEmpty ? "ok":"warn")
    }
    if exists(commander) {
        let ram=ProcessInfo.processInfo.physicalMemory>>30
        let ok=silicon && ram>=16 && ProcessInfo.processInfo.operatingSystemVersion.majorVersion>=14
        add("Commander · \(ram) GiB RAM",ok ? "Grundvoraussetzungen erfüllt. Modellauswahl im KI-Assistenten.":"Apple Silicon, macOS 14 und mindestens 16 GiB erforderlich.",ok ? "ok":"warn")
    }
    if full {
        for id in order {
            let p=catalog[id]!
            try checkArchive(p)
            let current=try version(p.dest,p)
            if current.isEmpty {continue}
            let newer=current.compare(p.version,options:.numeric) == .orderedDescending
            let ok=current==p.version && matches(id,p)
            add(p.name,ok ? "Aktuell · Signatur und Paket geprüft":newer ? "Neuere Version bleibt erhalten":"Aktualisieren oder reparieren",ok ? "ok":"warn")
        }
        let info=try connect("--suite-info")
        let roles=object(object(info,"config"),"modules")
        let ai=commanderState()
        if ai["installed"] as? Bool==true {
            let loaded=(try? run("/bin/launchctl",["print","gui/\(getuid())/de.kienzledoku.commander"])) != nil
            let port=ai["port"] as? Int ?? 8185
            add("Lokaler Commander · Port \(port)",loaded ? "Dienst bei macOS registriert":"Anmeldung oder Start des Dienstes prüfen",loaded ? "ok":"warn")
        }
        if !string(info,"revision").isEmpty {
            for id in ["t2med","cdn"] {
                let ok=(try? run(helper.path,["--test",id])) != nil
                add(id=="t2med" ? "T2med · FHIR":"T2med · CDN",ok ? "TLS-Verbindung geprüft":"Netz, Adresse und Freigabe prüfen",ok ? "ok":"warn")
            }
        }
        for id in modules where object(roles,id)["enabled"] as? Bool==true {
            let remote=string(object(roles,id),"mode")=="server" && id != "record" && id != "sms"
            let ok=(try? run(helper.path,["--test",id,"workstation"])) != nil
            add("Connect · "+id,ok ? (remote ? "Arbeitsplatz und TLS geprüft.":"Lokale Zuordnung geprüft"):"Zuordnung in Connect prüfen",ok ? "ok":"warn")
        }
    }
    return rows
}

func t2Request(_ input:Obj)throws->Obj {
    guard let port=input["cdn"] as? Int,(1...65535).contains(port) else {throw Failure("CDN-Port zwischen 1 und 65535 eingeben.")}
    return ["target":string(input,"target"),"ca_file":string(input,"ca"),"cdn_port":port]
}
struct CertificateReview {
    let connection:Obj, result:Obj
    init(_ input:Obj)throws {
        connection=try t2Request(input)
        result=try connect("--suite-certificates",["t2med":connection])
        guard string(result,"revision")==string(input,"revision") else {throw Failure("Connect wurde geändert. Bitte neu laden.")}
    }
    func approve(_ input:Obj,_ selected:[String])throws->[Obj] {
        guard try json(connection)==json(t2Request(input)),string(result,"revision")==string(input,"revision"),
              let reports=result["reports"] as? [Obj], let reviewed=result["reviewed"] as? Int,
              Set(selected).count==selected.count else {throw Failure("Zertifikate erneut prüfen.")}
        return try selected.map{id -> Obj in
            guard let report=reports.first(where:{string($0,"module")==id}),report["can_pin"] as? Bool==true,
                  string(report,"error").isEmpty,["t2med","cdn"].contains(id) else {throw Failure("Zertifikat kann nicht freigegeben werden.")}
            return ["module":id,"address":string(report,"address"),"sha256":string(report,"sha256"),"previous":string(report,"previous"),"reviewed":reviewed]
        }
    }
}
