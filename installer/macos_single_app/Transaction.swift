import Cocoa

let probe=URL(string:"kienzledoku://record")!
func setHandler(_ url:URL)throws {
    #if !SUITE_TEST
    if NSWorkspace.shared.urlForApplication(toOpen:probe)?.standardizedFileURL==url.standardizedFileURL {return}
    let done=DispatchSemaphore(value:0)
    var failure:Error?
    DispatchQueue.main.async {
        NSWorkspace.shared.setDefaultApplication(at:url,toOpenURLsWithScheme:"kienzledoku") {e in failure=e;done.signal()}
    }
    done.wait()
    if let e=failure {throw e}
    guard NSWorkspace.shared.urlForApplication(toOpen:probe)?.standardizedFileURL==url.standardizedFileURL else {throw Failure("macOS hat die Zuordnung zu Connect nicht übernommen.")}
    #endif
}
func prepareSystem()throws {
    if (try? systemDir.resourceValues(forKeys:[.isSymbolicLinkKey]).isSymbolicLink)==true {throw Failure("Systemordner ist ein Verweis. Bitte prüfen.")}
    if !fm.isWritableFile(atPath:systemDir.path) {
        #if SUITE_TEST
        try fm.createDirectory(at:systemDir,withIntermediateDirectories:true)
        #else
        _ = try run("/usr/bin/osascript",["-e",#"do shell script "test ! -L '/Library/Application Support/KienzleDoku' && /usr/bin/install -d -o root -g admin -m 0775 '/Library/Application Support/KienzleDoku'" with administrator privileges"#])
        #endif
    }
    if !fm.isWritableFile(atPath:systemDir.path) || !fm.isWritableFile(atPath:apps.path) {
        throw Failure("Bitte die Module als Mac-Administrator einrichten.")
    }
}
func configRecord(_ app:URL,_ values:Obj,_ write:Bool)throws {
    guard let py=python else {throw Failure("Python 3.12 fehlt.")}
    _ = try run(py,["-I","-B",app.appendingPathComponent("Contents/Resources/client.py").path,write ? "--suite-config":"--suite-check"],json(values))
}
func unpack(_ p:Package,_ into:URL)throws->URL {
    try checkArchive(p)
    _ = try run("/usr/bin/ditto",["-x","-k",p.zip.path,into.path])
    let app=into.appendingPathComponent(p.name)
    try verify(app)
    if try version(app,p) != p.version {throw Failure("Unerwartete Version von "+p.name)}
    return app
}
func restore(_ path:URL,_ bytes:Data?,_ rights:Int)throws {
    if let data=bytes {
        try data.write(to:path,options:.atomic)
        try fm.setAttributes([.posixPermissions:rights],ofItemAtPath:path.path)
    } else if exists(path) {try fm.removeItem(at:path)}
}
// Use the same exclusive lock as Connect. A later edit must survive a failed
// installation, particularly a new certificate approval or revocation.
func restoreSystem(_ old:Data?,written:String)throws->Bool {
    let path=systemFile.path+".lock"
    let lock=open(path,O_CREAT|O_EXCL|O_WRONLY|O_NOFOLLOW,0o600)
    guard lock>=0 else {return false}
    defer {close(lock);unlink(path)}
    guard let bytes=try prior(systemFile),digest(bytes)==written else {return false}
    try restore(systemFile,old,0o644)
    return true
}
func prior(_ path:URL)throws->Data? {exists(path) ? try Data(contentsOf:path) : nil}
func requireClosed(_ p:Package)throws {
    #if !SUITE_TEST
    if !NSRunningApplication.runningApplications(withBundleIdentifier:p.identifier).isEmpty {
        throw Failure("Bitte "+p.name+" und frühere Versionen vor der Änderung schließen.")
    }
    #endif
}
func apply(_ input:Obj,_ approved:String)throws->String {
    #if !SUITE_TEST
    // Verify the executing installer, including its helper and payload, in place.
    try verify(bundle.bundleURL)
    #endif
    let current=try plan(input)
    guard current.fingerprint==approved else {throw Failure("Plan veraltet. Bitte erneut prüfen.")}
    if current.useConnect {try prepareSystem()}
    let lock=apps.appendingPathComponent(".de.kienzledoku.module.lock")
    let fd=open(lock.path,O_CREAT|O_RDWR|O_NOFOLLOW,0o660)
    guard fd>=0 else {throw Failure("Zum Installieren bitte ein Administratorkonto verwenden.")}
    defer {close(fd)}
    guard flock(fd,LOCK_EX|LOCK_NB)==0 else {throw Failure("Der Installer ist bereits aktiv.")}
    let tx=apps.appendingPathComponent(".kd-"+UUID().uuidString)
    try fm.createDirectory(at:tx,withIntermediateDirectories:false,attributes:[.posixPermissions:0o700])
    let backup=tx.appendingPathComponent("Sicherung")
    try fm.createDirectory(at:backup,withIntermediateDirectories:false)
    let oldSystem=try prior(systemFile), oldProfile=try prior(profile)
    let previousHandler=NSWorkspace.shared.urlForApplication(toOpen:probe)
    var moved=[(URL,URL)](), added=[URL](), profileWritten=false, systemWritten=false, handlerAttempted=false
    var writtenRevision="", writtenProfile:Data?
    var pending=[String:URL](), preserve=false, notes=[String]()
    #if !SUITE_TEST
    let ocrFlag=home.appendingPathComponent("Library/Application Support/KienzleDoku/OCR/apply")
    var madeFlag=false
    #endif
    defer {if !preserve {try? fm.removeItem(at:tx)}}
    func save(_ url:URL)throws {
        if exists(url) {
            var folder=backup
            if url.deletingLastPathComponent().path == userApps.path {
                folder=backup.appendingPathComponent("Persönliche Programme")
                try fm.createDirectory(at:folder,withIntermediateDirectories:true)
            }
            let other=folder.appendingPathComponent(url.lastPathComponent+".saved")
            try fm.moveItem(at:url,to:other)
            moved.append((url,other))
        }
    }
    do {
        for id in current.install {
            let p=catalog[id]!, candidate=try unpack(p,tx)
            if id=="sms" && !smsReadable(candidate) {throw Failure("SMS-Programmrechte im Paket prüfen.")}
            if try version(p.dest,p)==p.version && matches(id,p) {
                notes.append(p.name+" · aktuell")
                continue
            }
            pending[id]=candidate
        }
        if !current.record.isEmpty {try configRecord(pending["record"] ?? catalog["record"]!.dest,current.record,false)}
        // The two Record names share a bundle ID. Checking both for running
        // instances must never schedule an unchanged new app for removal.
        let replacing=Set(pending.keys).union(current.remove)
        for id in replacing {try requireClosed(catalog[id]!)}
        if !current.legacy.isEmpty {try requireClosed(catalog["record"]!)}
        guard try plan(input).fingerprint==approved else {throw Failure("Bestand geändert. Bitte nochmals prüfen.")}
        if current.retireManager {
            #if !SUITE_TEST
            if !NSRunningApplication.runningApplications(withBundleIdentifier:priorManagerID).isEmpty {
                throw Failure("Bitte KienzleDoku Module vor dem Entfernen schließen.")
            }
            #endif
            try verify(priorManager)
            try save(priorManager)
        }
        for id in order where replacing.contains(id) {
            let p=catalog[id]!
            try save(p.dest)
            if let new=pending[id] {
                try fm.moveItem(at:new,to:p.dest)
                added.append(p.dest)
                try fm.setAttributes([.posixPermissions:0o755],ofItemAtPath:p.dest.path)
                try verify(p.dest)
                if id=="sms" && !smsReadable(p.dest) {throw Failure("SMS-Programmrechte prüfen.")}
                notes.append(p.name+" · installiert und geprüft")
            } else {
                notes.append(p.name+" · entfernt")
            }
        }
        if current.useConnect {
            let result=try connect("--suite-apply",current.request)
            systemWritten=result["changed"] as? Bool == true
            writtenRevision=string(result,"config_revision")
            _ = try run(current.removeConnect ? helper.path : catalog["connect"]!.bin.path,["--check"])
        }
        if !current.record.isEmpty {
            guard try prior(profile)==oldProfile else {throw Failure("Record-Konfiguration hat sich geändert.")}
            try configRecord(catalog["record"]!.dest,current.record,true)
            profileWritten=true
            writtenProfile=try prior(profile)
        }
        for item in (current.request["changes"] as? [Obj] ?? []) where item["enabled"] as? Bool==true {
            let id=string(item,"module")
            let args=string(item,"mode")=="server" ? ["--check-role",id,"workstation"] : ["--test",id,"workstation"]
            _ = try run(catalog["connect"]!.bin.path,args)
            if string(item,"mode")=="server" {
                #if !SUITE_TEST
                let online=(try? run(helper.path,["--test",id,"workstation"])) != nil
                notes.append(id+" · "+(online ? "TLS-Verbindung geprüft":"Server oder Zertifikat in Connect prüfen"))
                #else
                notes.append(id+" · Serververbindung in Connect prüfen.")
                #endif
            } else {notes.append(id+" · lokale Zuordnung geprüft")}
            if id=="datenpflege" {
                notes.append("Datenpflege · iPads in Connect verwalten und das Standardgerät wählen. Nur bei aktiver IP-Beschränkung muss der Server die IP-Adresse oder das Netz dieses Mac zulassen.")
            }
            if id=="sms" {notes.append("SMS · Versandweg in der App einrichten.")}
            if id=="ocr" && string(item,"mode")=="local" {
                _ = try run(catalog[id]!.bin.path,["--check"])
                #if !SUITE_TEST
                if input["firstWrite"] as? Bool == true && !moved.contains(where:{$0.0==catalog[id]!.dest}) && pending[id] != nil && !exists(ocrFlag) {
                    try fm.createDirectory(at:ocrFlag.deletingLastPathComponent(),withIntermediateDirectories:true,attributes:[.posixPermissions:0o700])
                    try Data().write(to:ocrFlag,options:.withoutOverwriting)
                    madeFlag=true
                }
                #endif
            }
            if id=="befundwand" && string(item,"mode")=="local" {_ = try run(catalog[id]!.bin.path,["--check"])}
        }
        if current.useConnect && !current.removeConnect {
            handlerAttempted=true
            try setHandler(catalog["connect"]!.dest)
        }
        if !current.legacy.isEmpty {
            let p=catalog["record"]!
            if current.install.contains("record") {
                guard try version(p.dest,p)==p.version, fm.isExecutableFile(atPath:p.bin.path),
                      exists(p.dest.appendingPathComponent("Contents/Resources/payload/kienzledoku.py"))
                else {throw Failure("Die neue Record-App ist unvollständig.")}
                try verify(p.dest)
            }
            try requireClosed(p)
            for item in current.legacy {
                guard legacyPaths().contains(item.url), LegacyRecord(item.url)==item else {
                    throw Failure("Die alte Record-App wurde inzwischen geändert. Bitte erneut prüfen.")
                }
                try save(item.url)
                #if SUITE_TEST
                if ProcessInfo.processInfo.environment["KD_BREAK"]=="afterLegacy" {throw Failure("Abbruch nach Sicherung der alten Record-App.")}
                #endif
            }
            notes.append("Die alte Record-App wurde aus „Programme“ entfernt.")
        }
        #if !SUITE_TEST
        if current.request["t2med"] != nil && !current.removeConnect {
            for id in ["t2med","cdn"] {
                let ok=(try? run(helper.path,["--test",id])) != nil
                notes.append((id=="t2med" ? "T2med/FHIR":"T2med/CDN")+(ok ? " · TLS geprüft":" · offen, Verbindung und Freigabe in Connect prüfen"))
            }
        }
        #endif
        if let pins=current.request["pins"] as? [Obj] {
            for pin in pins {notes.append("Zertifikat bestätigt · "+string(pin,"address"))}
        }
        if !moved.isEmpty {
            #if !SUITE_TEST
            do {
                try fm.trashItem(at:backup,resultingItemURL:nil)
                notes.append("Bisherige Programme liegen als Sicherung im Papierkorb.")
            } catch {preserve=true;notes.append("Programmsicherung: "+backup.path)}
            #endif
        }
        return (["Einrichtung abgeschlossen."]+notes).joined(separator:"\n")
    } catch {
        var cause=error.localizedDescription
        do {
            #if !SUITE_TEST
            if madeFlag {try fm.removeItem(at:ocrFlag)}
            #endif
            if profileWritten {
                if let writtenProfile=writtenProfile,try prior(profile)==writtenProfile {try restore(profile,oldProfile,0o600)}
                else {cause+="\nRecord wurde zwischenzeitlich geändert. Einstellungen prüfen."}
            }
            if systemWritten,try !restoreSystem(oldSystem,written:writtenRevision) {
                cause+="\nConnect wird bearbeitet oder wurde geändert. Aktuelle Einstellungen blieben erhalten. Bitte prüfen."
            }
            for target in added.reversed() {try fm.moveItem(at:target,to:tx.appendingPathComponent(UUID().uuidString))}
            for (dest,old) in moved.reversed() {try fm.moveItem(at:old,to:dest)}
            if handlerAttempted,let url=previousHandler,exists(url) {try setHandler(url)}
        } catch {preserve=true;throw Failure(cause+"\nRückkehr unvollständig. Bitte prüfen: "+tx.path)}
        throw Failure(cause+"\nKeine neuen Programme aktiviert.")
    }
}
