import AppKit
import WebKit

final class Panel: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler {
    private let port: Int
    private let token: String
    let view: WKWebView
    private let smoke: Bool
    var result: ((Bool) -> Void)?
    private var address: String { "http://127.0.0.1:\(port)" }

    init(port: Int, token: String, smoke: Bool) {
        self.port = port
        self.token = token
        self.smoke = smoke
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1180, height: 790), configuration: config)
        super.init()
        view.navigationDelegate = self
        view.uiDelegate = self
        let prefs = UserDefaults.standard
        let language = !smoke && prefs.string(forKey: "language") == "tr" ? "tr" : "en"
        let saved = prefs.string(forKey:"guide.v1") ?? ""
        let guide = !smoke && Self.validGuide(saved) ? saved : ""
        let starSeen = !smoke && prefs.bool(forKey: "githubStar.v1")
        let script = """
        if (location.origin === '\(address)') {
          if (!localStorage.getItem('findaso.language')) localStorage.setItem('findaso.language','\(language)')
          if ('\(guide)' && !localStorage.getItem('findaso.guide.v1')) localStorage.setItem('findaso.guide.v1','\(guide)')
          if (\(starSeen)) localStorage.setItem('findaso.githubStar.v1','1')
          new MutationObserver(records => {
            for (const record of records) {
              if (record.target !== document.documentElement) continue
              if (record.attributeName === 'lang')
                window.webkit.messageHandlers.language.postMessage(document.documentElement.lang)
              if (record.attributeName === 'data-findaso-guide')
                window.webkit.messageHandlers.guide.postMessage(document.documentElement.dataset.findasoGuide)
              if (record.attributeName === 'data-findaso-star')
                window.webkit.messageHandlers.star.postMessage(document.documentElement.dataset.findasoStar)
            }
          }).observe(document, {attributes:true, subtree:true, attributeFilter:['lang','data-findaso-guide','data-findaso-star']})
        }
        """
        let controller = view.configuration.userContentController
        // A constant display hint only. Keep credentials and native handlers out of the page world.
        controller.addUserScript(WKUserScript(source: "window.findASOMac = true",
                                              injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .page))
        controller.add(self, contentWorld: .defaultClient, name: "language")
        controller.add(self, contentWorld: .defaultClient, name: "guide")
        controller.add(self, contentWorld: .defaultClient, name: "star")
        controller.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentStart,
                                              forMainFrameOnly: true, in: .defaultClient))
    }

    func start() { view.load(URLRequest(url: URL(string: address + "/")!)) }
    func stop() {
        view.stopLoading()
        view.navigationDelegate = nil
        view.uiDelegate = nil
        view.configuration.userContentController.removeScriptMessageHandler(forName: "language", contentWorld: .defaultClient)
        view.configuration.userContentController.removeScriptMessageHandler(forName: "guide", contentWorld: .defaultClient)
        view.configuration.userContentController.removeScriptMessageHandler(forName: "star", contentWorld: .defaultClient)
        result = nil
    }

    private func local(_ url: URL?) -> Bool {
        guard let u = url else { return false }
        return u.scheme == "http" && u.host == "127.0.0.1" && u.port == port && u.user == nil && u.password == nil
    }

    // Only this fixed grammar is interpolated into the startup script.
    private static func validGuide(_ value: String) -> Bool {
        value == "done" || (value.utf8.count <= 84 &&
            value.range(of: #"\A(start|app|market|ads|ai|mcp|search|finish|done)\|[A-Z]{2}\|[A-Za-z0-9-]{2,24}(\|2(\|[0-9]{1,16}\|[0-9]{1,16})?)?\z"#,
                        options: .regularExpression) != nil)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard !smoke, message.frameInfo.isMainFrame, local(message.frameInfo.request.url),
              let value = message.body as? String else { return }
        if message.name == "language", ["tr","en"].contains(value) {
            UserDefaults.standard.set(value, forKey: "language")
        } else if message.name == "guide", Self.validGuide(value) {
            UserDefaults.standard.set(value, forKey: "guide.v1")
        } else if message.name == "star", value == "1" {
            UserDefaults.standard.set(true, forKey: "githubStar.v1")
        }
    }

    func webView(_ webView: WKWebView, didReceive challenge: URLAuthenticationChallenge,
                 completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let p = challenge.protectionSpace
        if p.authenticationMethod == NSURLAuthenticationMethodServerTrust {
            completionHandler(.performDefaultHandling, nil)
        } else if challenge.previousFailureCount == 0 && !p.isProxy() &&
                    p.authenticationMethod == NSURLAuthenticationMethodHTTPBasic && p.host == "127.0.0.1" &&
                    p.port == port && p.protocol == "http" && p.realm == "FindASO" {
            completionHandler(.useCredential, URLCredential(user: "findaso", password: token, persistence: .forSession))
        } else { completionHandler(.cancelAuthenticationChallenge, nil) }
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { decisionHandler(.cancel); return }
        if action.shouldPerformDownload && (local(url) || url.absoluteString.hasPrefix("blob:" + address + "/")) {
            decisionHandler(.download)
        } else if local(url) && action.targetFrame?.isMainFrame == true {
            decisionHandler(.allow)
        } else {
            if !smoke && action.navigationType == .linkActivated && !local(url) &&
                ["http","https"].contains(url.scheme ?? "") && url.host != nil {
                NSWorkspace.shared.open(url)
            }
            decisionHandler(.cancel)
        }
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }
    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        guard local(response.response.url) else { decisionHandler(.cancel); return }
        decisionHandler(response.canShowMIMEType ? .allow : .download)
    }
    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) {
        download.delegate = self
    }
    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                  suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
        guard !smoke, let window = view.window else { completionHandler(nil); return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = (suggestedFilename as NSString).lastPathComponent
        panel.beginSheetModal(for: window) { response in completionHandler(response == .OK ? panel.url : nil) }
    }
    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void) {
        guard !smoke, local(frame.request.url), let window = view.window else { completionHandler(false); return }
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: "OK")
        alert.addButton(withTitle: "Cancel")
        alert.beginSheetModal(for: window) { completionHandler($0 == .alertFirstButtonReturn) }
    }
    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping () -> Void) {
        guard !smoke, local(frame.request.url), let window = view.window else { completionHandler(); return }
        let alert = NSAlert()
        alert.messageText = message
        alert.beginSheetModal(for: window) { _ in completionHandler() }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        guard local(webView.url) else { result?(false); return }
        let verify = """
        for (let n=0; n<100; n++) {
            if (document.querySelector('#root button') && document.querySelector('#root').innerText.length > 30) {
                if (\(smoke ? "true" : "false") && (!document.querySelector('.guide [aria-current="step"]') ||
                    window.findASOMac !== true || document.documentElement.lang !== 'en' ||
                    document.querySelectorAll('.guide-steps li').length !== 8 ||
                    document.querySelector('.guide [data-slot=market-trigger]') !== null)) {
                    await new Promise(r=>setTimeout(r,100))
                    continue
                }
                const check=await fetch('/api/v1/status')
                return check.ok && (await check.json()).workers.ready === true
            }
            await new Promise(r=>setTimeout(r,100))
        }
        return false
        """
        webView.callAsyncJavaScript(verify, arguments: [:], in: nil, in: .page) { [weak self] state in
            self?.result?((try? state.get() as? Bool) == true)
        }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        if result != nil { result?(false) }
        else if (error as NSError).code != NSURLErrorCancelled, local(webView.url) {
            webView.reload()
        }
    }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { start() }
}
