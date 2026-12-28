import AppKit
import ServiceManagement

final class Application: NSObject, NSApplicationDelegate, NSWindowDelegate, NSMenuDelegate {
    let smoke = CommandLine.arguments.contains("--smoke")
    let local = Bundle.main.bundleIdentifier?.hasSuffix(".local") == true
    let app = NSApplication.shared
    let worker = Process()
    let input = Pipe()
    let output = Pipe()
    var temporary: URL?
    var panel: Panel?
    var window: NSWindow!
    var status: NSStatusItem!
    var launch: NSMenuItem!
    var stateItem: NSMenuItem!
    var state = "START"
    var quitting = false
    var verified = false
    var smokeStatus: Int32 = 1
    var phase = "FindASO"
    var failure: String?
    var en: Bool { UserDefaults.standard.string(forKey: "language") != "tr" }
    func tr(_ text: String, _ english: String) -> String { en ? english : text }

    func applicationDidFinishLaunching(_ notification: Notification) {
        signal(SIGPIPE, SIG_IGN)
        let login = NSAppleEventManager.shared().currentAppleEvent?
            .paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
        if !smoke, let id = Bundle.main.bundleIdentifier,
           let other = NSRunningApplication.runningApplications(withBundleIdentifier: id)
            .first(where: { $0.processIdentifier != ProcessInfo.processInfo.processIdentifier }) {
            NSWorkspace.shared.openApplication(at: other.bundleURL!, configuration: .init()) { _, _ in self.app.terminate(nil) }
            return
        }
        if !smoke { menus() }
        window = NSWindow(contentRect: NSRect(x: 0,y: 0,width: 1180,height: 790),
                          styleMask: [.titled,.resizable,.closable,.miniaturizable], backing: .buffered, defer: false)
        window.minSize = NSSize(width: 800,height: 560)
        window.title = local ? "FindASO · Local" : "FindASO"
        window.center()
        window.isReleasedWhenClosed = false
        window.delegate = self
        showPhase(tr("Yerel veri deposu açılıyor…","Opening local storage…"))
        if !login && !smoke { show() }

        var home = FileManager.default.homeDirectoryForCurrentUser
        do {
            if smoke {
                home = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
                try FileManager.default.createDirectory(at: home, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
                temporary = home
                DispatchQueue.main.asyncAfter(deadline: .now()+120) { if !self.quitting { self.app.terminate(nil) } }
            }
            worker.executableURL = Bundle.main.executableURL!.deletingLastPathComponent().appendingPathComponent("findaso-core")
            worker.environment = ["HOME":home.path, "PATH":"/usr/bin:/bin", "LANG":"C"]
            worker.arguments = ["desktop"]
            worker.standardInput = input
            worker.standardOutput = output
            worker.standardError = FileHandle.nullDevice
            worker.terminationHandler = { process in
                DispatchQueue.main.async { self.finished(process.terminationStatus) }
            }
            try worker.run()
        } catch { finished(1); return }
        NSWorkspace.shared.notificationCenter.addObserver(self, selector: #selector(wake),
                                                           name: NSWorkspace.didWakeNotification, object:nil)
        DispatchQueue.global(qos:.userInitiated).async {
            var buffer = Data()
            let handle = self.output.fileHandleForReading
            while true {
                let data = handle.availableData
                if data.isEmpty { break }
                buffer.append(data)
                while let nl = buffer.firstIndex(of: 10) {
                    let line = String(decoding:buffer[..<nl], as: UTF8.self)
                    buffer.removeSubrange(...nl)
                    DispatchQueue.main.async { self.receive(line) }
                }
            }
        }
    }

    func showPhase(_ text: String) {
        phase = text
        let container = NSView(frame: window.contentView!.bounds)
        let label = NSTextField(labelWithString: text)
        label.font = .systemFont(ofSize: 15, weight: .medium)
        let spinner = NSProgressIndicator()
        spinner.style = .spinning
        spinner.startAnimation(nil)
        let stack = NSStackView(views:[spinner,label])
        stack.orientation = .vertical
        stack.spacing = 16
        stack.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo:container.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo:container.centerYAnchor)])
        window.contentView = container
    }

    func receive(_ line: String) {
        guard !quitting, worker.isRunning else { return }
        switch line {
        case "STATE OK", "STATE DISK", "STATE WORKERS":
            state = String(line.dropFirst(6))
            status?.button?.toolTip = stateLabel
        case "NEW","EXISTING":
            do {
                let value = try Credentials.get(new:line=="NEW",testing:smoke)
                try input.fileHandleForWriting.write(contentsOf:Data((value+"\n").utf8))
            } catch {
                failure = tr("Anahtar Zinciri erişimi gerekiyor. Kayıtlı anahtarı geri yükleyin.",
                             "Keychain access is required. Restore the saved key.")
                try? input.fileHandleForWriting.close()
            }
        case "DATABASE": showPhase(tr("PostgreSQL başlatılıyor…","Starting PostgreSQL…"))
        case "VERIFY": showPhase(tr("Şema ve yedekler denetleniyor…","Checking schema and backups…"))
        case "PANEL": showPhase(tr("İşçiler ve panel başlatılıyor…","Starting workers and panel…"))
        default:
            let fields = line.split(separator:" ")
            guard fields.count == 4, fields[0] == "READY", Int32(fields[1]) == worker.processIdentifier,
                  let port = Int(fields[2]), (1...65535).contains(port), fields[3].count >= 32, panel == nil else { return }
            let view = Panel(port:port,token:String(fields[3]),smoke:smoke)
            panel = view
            window.contentView = view.view
            view.result = { [weak self] success in
                guard let self, !self.quitting, !self.verified else { return }
                if !success {
                    self.failure = self.tr("Yerel panel doğrulanamadı.","Local panel verification failed.")
                    try? self.input.fileHandleForWriting.close()
                } else if !self.verified {
                    self.verified = true
                    self.panel?.result = nil
                    if self.smoke { self.smokeStatus = 0; self.app.terminate(nil) }
                    else { self.registerIfNeeded() }
                }
            }
            view.start()
        }
    }

    func finished(_ code:Int32) {
        if let temporary { try? FileManager.default.removeItem(at:temporary) }
        if smoke { exit(code == 0 ? smokeStatus : 1) }
        if quitting {
            if code != 0 && verified {
                let alert = NSAlert()
                alert.messageText = tr("Kapanış doğrulanamadı.","Shutdown could not be verified.")
                alert.informativeText = tr("Güncellemeden önce uygulamayı yeniden açıp verileri kontrol edin.",
                                           "Reopen the app and verify your data before updating.")
                alert.runModal()
            }
            app.reply(toApplicationShouldTerminate:true)
            return
        }
        panel?.stop()
        let alert = NSAlert()
        alert.messageText = failure ?? tr("FindASO güvenle başlatılamadı.","FindASO could not start safely.")
        alert.informativeText = phase + "\n" + tr("Veriler sıfırlanmadı. Diğer kopyaları kapatın. Disk alanını, sürümü ve Anahtar Zinciri’ni kontrol edin.",
                                                 "Data was preserved. Close other copies and check free space, version and Keychain.")
        alert.runModal()
        app.terminate(nil)
    }

    @objc func wake() {
        if !quitting && worker.isRunning { try? input.fileHandleForWriting.write(contentsOf:Data("wake\n".utf8)) }
    }
    @objc func show() {
        guard !quitting, window != nil else { return }
        app.setActivationPolicy(.regular)
        window.makeKeyAndOrderFront(nil)
        app.activate()
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        show()
        return true
    }
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        app.setActivationPolicy(.accessory)
        return false
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if !worker.isRunning { return .terminateNow }
        if !quitting {
            quitting = true
            panel?.stop()
            showPhase(tr("İşler tamamlanıyor…","Finishing active jobs…"))
            try? input.fileHandleForWriting.close()
        }
        return .terminateLater
    }

    func menus() {
        let menu = NSMenu()
        menu.delegate = self
        let label = Bundle.main.object(forInfoDictionaryKey:"CFBundleShortVersionString") as? String ?? ""
        menu.addItem(withTitle:"FindASO \(label)" + (local ? " · Local" : ""),action:nil,keyEquivalent:"")
        stateItem = menu.addItem(withTitle:stateLabel,action:nil,keyEquivalent:"")
        menu.addItem(.separator())
        menu.addItem(withTitle:tr("Paneli Aç","Open Panel"),action:#selector(show),keyEquivalent:"o").target=self
        launch = menu.addItem(withTitle:tr("Oturum Açıldığında Başlat","Start at Login"),action:#selector(toggleLogin),keyEquivalent:"")
        launch.target=self
        if let url = releases {
            let link = menu.addItem(withTitle:tr("GitHub Sürümleri","GitHub Releases"),action:#selector(openReleases),keyEquivalent:"")
            link.toolTip = url.absoluteString
            link.target=self
        }
        menu.addItem(.separator())
        menu.addItem(withTitle:tr("FindASO’dan Çık","Quit FindASO"),action:#selector(NSApplication.terminate(_:)),keyEquivalent:"q")
        status = NSStatusBar.system.statusItem(withLength:NSStatusItem.squareLength)
        status.button?.image=NSImage(systemSymbolName:"chart.bar.fill",accessibilityDescription:"FindASO")
        status.button?.toolTip = local ? "FindASO Local" : "FindASO"
        status.menu = menu
        let main = NSMenu()
        let appMenu = NSMenu()
        appMenu.addItem(withTitle:tr("Pencereyi Kapat","Close Window"),action:#selector(NSWindow.performClose(_:)),keyEquivalent:"w")
        appMenu.addItem(withTitle:tr("FindASO’dan Çık","Quit FindASO"),action:#selector(NSApplication.terminate(_:)),keyEquivalent:"q")
        main.addItem(withTitle:"FindASO",action:nil,keyEquivalent:"").submenu = appMenu
        let edit = NSMenu(title:tr("Düzenle","Edit"))
        for (title,action,key) in [(tr("Geri Al","Undo"),"undo:","z"),(tr("Kes","Cut"),"cut:","x"),
                                    (tr("Kopyala","Copy"),"copy:","c"),(tr("Yapıştır","Paste"),"paste:","v"),
                                    (tr("Tümünü Seç","Select All"),"selectAll:","a")] {
            edit.addItem(withTitle:title,action:Selector(action),keyEquivalent:key)
        }
        main.addItem(withTitle:edit.title,action:nil,keyEquivalent:"").submenu = edit
        app.mainMenu=main
    }

    var releases: URL? {
        guard let repo = Bundle.main.object(forInfoDictionaryKey:"FindASORepository") as? String, !repo.isEmpty else {return nil}
        return URL(string:"https://github.com/\(repo)/releases/latest")
    }
    @objc func openReleases() { if let releases { NSWorkspace.shared.open(releases) } }
    var stateLabel: String {
        if failure != nil { return tr("Hata","Error") }
        if quitting { return tr("Kapanıyor…","Stopping…") }
        switch state {
        case "OK": return tr("Hazır","Ready")
        case "DISK": return tr("Disk kontrolü nedeniyle bekliyor","Paused by disk protection")
        case "WORKERS": return tr("İşçiler bekleniyor","Waiting for workers")
        default: return tr("Başlatılıyor…","Starting…")
        }
    }
    func menuNeedsUpdate(_ menu: NSMenu) {
        stateItem.title = stateLabel
        menu.item(withTitle:"Paneli Aç")?.title = tr("Paneli Aç","Open Panel")
        menu.item(withTitle:"Open Panel")?.title = tr("Paneli Aç","Open Panel")
        menu.items.last?.title = tr("FindASO’dan Çık","Quit FindASO")
        let state = SMAppService.mainApp.status
        launch.title = state == .requiresApproval ? tr("Giriş iznini onayla…","Approve login item…") : tr("Oturum Açıldığında Başlat","Start at Login")
        launch.state = state == .enabled ? .on : state == .requiresApproval ? .mixed : .off
    }
    func registerIfNeeded() {
        let prefs = UserDefaults.standard
        guard !smoke, !prefs.bool(forKey:"loginConfigured") else { return }
        // Never register a transient build path or a mounted disk image.
        let parent = Bundle.main.bundleURL.deletingLastPathComponent().standardizedFileURL.path
        let homeApps = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Applications").path
        guard parent == "/Applications" || parent == homeApps else { return }
        prefs.set(true,forKey:"loginConfigured")
        if SMAppService.mainApp.status == .notRegistered { toggleLogin() }
    }
    @objc func toggleLogin() {
        do {
            switch SMAppService.mainApp.status {
            case .enabled: try SMAppService.mainApp.unregister()
            case .requiresApproval: SMAppService.openSystemSettingsLoginItems()
            default: try SMAppService.mainApp.register()
            }
        } catch {
            let alert = NSAlert()
            alert.messageText = tr("Oturum açma ayarı değiştirilemedi.","Unable to change login setting.")
            alert.informativeText = error.localizedDescription
            alert.runModal()
        }
    }
}

let delegate = Application()
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
app.delegate = delegate
app.run()
