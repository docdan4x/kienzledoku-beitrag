import Cocoa
import WebKit

func cli(_ arg:String)throws {
    if arg=="--self-test" {
        guard Set(catalog.keys)==Set(order) else {throw Failure("Unvollständiger Modulkatalog.")}
        for p in catalog.values {try checkArchive(p)}
        let v=try run(helper.path,["--version"])
        guard String(decoding:v,as:UTF8.self).contains("2.2.0"),exists(bench) else {throw Failure("Falsche Beilage.")}
        if exists(commander) {try verify(commander)}
        print("KienzleDoku \(installerVersion) · Connect 2.2.0 · \(catalog.count) Archive geprüft · Commander \(exists(commander))")
        return
    }
    if arg=="--state" {print(String(decoding:try json(state()),as:UTF8.self));return}
    let input=try read(FileHandle.standardInput.readDataToEndOfFile())
    if arg=="--plan" {
        let p=try plan(input)
        print(String(decoding:try json(["changes":p.lines,"revision":p.fingerprint,"changed":false]),as:UTF8.self))
        return
    }
    #if SUITE_TEST
    if arg=="--test-tls" {
        let review=try CertificateReview(input)
        let selected=input["approve"] as? [String] ?? []
        let pins=try review.approve(input,selected)
        var request=input
        request["pins"]=pins
        if !pins.isEmpty {_ = try apply(request,plan(request).fingerprint)}
        print(String(decoding:try json(review.result),as:UTF8.self))
        return
    }
    if arg=="--test-profile" {print(String(decoding:try json(safeProfile(input)),as:UTF8.self));return}
    if arg=="--test-resume" {try remember(input);return}
    if arg=="--test-apply" {print(try apply(input,plan(input).fingerprint));return}
    #endif
    throw Failure("Aufruf mit --state, --self-test oder --plan")
}
if let arg=CommandLine.arguments.dropFirst().first, arg.hasPrefix("--") {
    do {try cli(arg);exit(0)} catch {fputs(error.localizedDescription+"\n",stderr);exit(1)}
}
final class Manager:NSObject,NSApplicationDelegate,NSWindowDelegate,WKScriptMessageHandler,WKNavigationDelegate {
    var window:NSWindow!
    var web:WKWebView!
    var busy=false
    var completed=false
    var pending:(Obj,String)?
    var certificates:CertificateReview?
    func applicationDidFinishLaunching(_ note:Notification) {
        let cfg=WKWebViewConfiguration()
        cfg.userContentController.add(self,name:"suite")
        web=WKWebView(frame:.zero,configuration:cfg)
        web.navigationDelegate=self
        let frame=NSRect(x:0,y:0,width:min(1040,(NSScreen.main?.visibleFrame.width ?? 1100)-35),height:min(805,(NSScreen.main?.visibleFrame.height ?? 860)-55))
        window=NSWindow(contentRect:frame,styleMask:[.titled,.closable,.resizable,.miniaturizable],backing:.buffered,defer:false)
        window.title="KienzleDoku \(installerVersion) installieren"
        window.delegate=self
        window.minSize=NSSize(width:800,height:580)
        window.contentView=web
        window.center()
        window.makeKeyAndOrderFront(nil)
        let menu=NSMenu(), edit=NSMenu(title:"Bearbeiten")
        let rootItem=menu.addItem(withTitle:"KienzleDoku",action:nil,keyEquivalent:"")
        let appMenu=NSMenu()
        appMenu.addItem(withTitle:"Beenden",action:#selector(NSApplication.terminate(_:)),keyEquivalent:"q")
        rootItem.submenu=appMenu
        menu.addItem(withTitle:"Bearbeiten",action:nil,keyEquivalent:"").submenu=edit
        for (title,name,key) in [("Ausschneiden","cut:","x"),("Kopieren","copy:","c"),("Einsetzen","paste:","v"),("Alles auswählen","selectAll:","a")] {
            edit.addItem(withTitle:title,action:NSSelectorFromString(name),keyEquivalent:key)
        }
        NSApp.mainMenu=menu
        NSApp.activate(ignoringOtherApps:true)
        let file=res.appendingPathComponent("suite.html")
        web.loadFileURL(file,allowingReadAccessTo:file)
    }
    func webView(_ view:WKWebView,decidePolicyFor action:WKNavigationAction,decisionHandler:@escaping(WKNavigationActionPolicy)->Void) {
        decisionHandler(action.request.url?.standardizedFileURL==res.appendingPathComponent("suite.html").standardizedFileURL ? .allow:.cancel)
    }
    func send(_ o:Obj) {
        busy=false
        if let data=try? json(o) {
            web.evaluateJavaScript("receive(JSON.parse(new TextDecoder().decode(Uint8Array.from(atob('"+data.base64EncodedString()+"'),c=>c.charCodeAt(0)))))")
        }
    }
    func userContentController(_ controller:WKUserContentController,didReceive message:WKScriptMessage) {
        guard message.frameInfo.isMainFrame, !busy,let o=message.body as? Obj else {return}
        let action=string(o,"action")
        let input=object(o,"input")
        if action=="quit" {
            if completed {NSApp.terminate(self)}
            return
        }
        if action=="open" {
            let item=string(o,"id")
            let location:URL?
            switch item {
            case "commander":location=commander
            case "bench":
                // Bench writes reports next to its executable. The DMG is read-only.
                do {
                    let folder=profile.deletingLastPathComponent().appendingPathComponent("KienzleBench")
                    try fm.createDirectory(at:folder,withIntermediateDirectories:true,attributes:[.posixPermissions:0o700])
                    let dest=folder.appendingPathComponent(bench.lastPathComponent)
                    let data=try Data(contentsOf:bench,options:.mappedIfSafe)
                    if exists(dest) {
                        guard (try fm.attributesOfItem(atPath:dest.path)[.type] as? FileAttributeType) == .typeRegular,
                              try digest(Data(contentsOf:dest,options:.mappedIfSafe))==digest(data) else {
                            throw Failure("Abweichende Datei im KienzleBench-Ordner. Bitte prüfen.")
                        }
                    } else {
                        try data.write(to:dest,options:.withoutOverwriting)
                        try fm.setAttributes([.posixPermissions:0o700],ofItemAtPath:dest.path)
                    }
                    location=dest
                } catch { send(["error":error.localizedDescription]);return }
            case "help":location=res.appendingPathComponent("Installation.txt")
            case "connect","record","sms","diktat":location=catalog[item]?.dest
            default:location=nil
            }
            if let url=location, exists(url), NSWorkspace.shared.open(url) {send(["opened":true])}
            else {send(["error":"Diese Anwendung ist noch nicht installiert."])}
            return
        }
        if action=="import" || action=="export" {
            busy=true
            do {send(try profileDialog(action,input))} catch {send(["error":error.localizedDescription])}
            return
        }
        let reviewed=certificates
        certificates=nil
        let prior=pending
        pending=nil
        busy=true
        DispatchQueue.global(qos:.userInitiated).async {
            do {
                switch action {
                case "state","discard":
                    if action=="discard" && exists(pendingProfile) {try fm.removeItem(at:pendingProfile)}
                    let info=try state()
                    DispatchQueue.main.async {self.completed=false;self.send(["info":info])}
                case "preflight","diagnose":
                    let checks=try preflight(input,full:action=="diagnose")
                    DispatchQueue.main.async {self.send(["checks":checks,"diagnose":action=="diagnose"])}
                case "certificates":
                    let review=try CertificateReview(input)
                    DispatchQueue.main.async {self.certificates=review;self.send(["certificates":review.result])}
                case "plan":
                    var request=input
                    request.removeValue(forKey:"pins")
                    if let ids=request.removeValue(forKey:"approve") as? [String],!ids.isEmpty {
                        guard let review=reviewed else {throw Failure("Zertifikate erneut prüfen.")}
                        request["pins"]=try review.approve(input,ids)
                    }
                    let frozen=request
                    // Preserve the choice even if a prerequisite is still missing.
                    try remember(frozen)
                    let p=try plan(frozen)
                    DispatchQueue.main.async {self.pending=(frozen,p.fingerprint);self.send(["lines":p.lines])}
                case "apply":
                    guard let prior=prior else { throw Failure("Bitte Auswahl erneut prüfen.") }
                    let summary=try apply(prior.0,prior.1)
                    try? fm.removeItem(at:pendingProfile)
                    DispatchQueue.main.async {self.completed=true;self.send(["summary":summary])}
                default:throw Failure("Aktion nicht verfügbar.")
                }
            } catch {
                DispatchQueue.main.async {self.send(["error":error.localizedDescription])}
            }
        }
    }
    func windowShouldClose(_ sender:NSWindow)->Bool {!busy}
    func applicationShouldTerminateAfterLastWindowClosed(_ sender:NSApplication)->Bool {true}
    func applicationShouldTerminate(_ sender:NSApplication)->NSApplication.TerminateReply {busy ? .terminateCancel:.terminateNow}
}
let app=NSApplication.shared
let manager=Manager()
app.setActivationPolicy(.regular)
app.delegate=manager
app.run()
