// The Mac app: a window around the Polymath program, which it starts and which
// quits with it.
import AppKit
import WebKit

final class Window: NSWindow {
    // The page has handled the key already. Without this, every key beeps.
    override func keyDown(with event: NSEvent) {}
}

final class App: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate {
    let program = Process()
    let lifeline = Pipe() // the program quits when this closes, however we end
    let output = Pipe()
    let errors = Pipe()
    var said = ""
    var window: Window!
    var web: WKWebView!
    var quitting = false

    func applicationDidFinishLaunching(_: Notification) {
        makeMenu()
        makeWindow()
        program.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/polymath")
        program.arguments = ["-app"] + CommandLine.arguments.dropFirst()
        program.standardInput = lifeline
        program.standardOutput = output
        program.standardError = errors
        output.fileHandleForReading.readabilityHandler = { [weak self] file in
            let text = String(decoding: file.availableData, as: UTF8.self)
            if text.isEmpty { file.readabilityHandler = nil }
            DispatchQueue.main.async { self?.heard(text) }
        }
        program.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async { self?.programEnded() }
        }
        do { try program.run() } catch { fail(error.localizedDescription) }
    }

    func heard(_ text: String) {
        guard web.url == nil, !web.isLoading else { return }
        said += text
        // Only whole lines: the last one may still be on its way.
        for line in said.components(separatedBy: "\n").dropLast() where line.hasPrefix("Your window: ") {
            if let url = URL(string: String(line.dropFirst(13))) { web.load(URLRequest(url: url)) }
        }
    }

    func programEnded() {
        if quitting { return }
        if program.terminationStatus == 75 { // it has replaced this app with a new version
            quitting = true
            let open = Process()
            open.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            open.arguments = ["-n", Bundle.main.bundlePath]
            do { try open.run() } catch { quitting = false; return fail("Polymath was updated. Please open it again.") }
            open.waitUntilExit()
            return NSApp.terminate(nil)
        }
        let why = String(decoding: errors.fileHandleForReading.availableData, as: UTF8.self)
        fail(why.isEmpty ? "The game stopped unexpectedly." : why)
    }

    func fail(_ why: String) {
        quitting = true
        let alert = NSAlert()
        alert.messageText = "Polymath has to quit"
        alert.informativeText = why
        alert.runModal()
        NSApp.terminate(nil)
    }

    // Quitting ends a game that runs on this Mac, so ask first.
    func applicationShouldTerminate(_: NSApplication) -> NSApplication.TerminateReply {
        if !quitting, let url = web.url, url.host == "127.0.0.1", url.query?.contains("host=") == true {
            let alert = NSAlert()
            alert.messageText = "Quit Polymath?"
            alert.informativeText = "This ends the game on this Mac, also for a friend who is playing with you."
            alert.addButton(withTitle: "Quit")
            alert.addButton(withTitle: "Cancel")
            if alert.runModal() != .alertFirstButtonReturn { return .terminateCancel }
        }
        quitting = true
        return .terminateNow
    }

    func windowShouldClose(_: NSWindow) -> Bool {
        NSApp.terminate(nil)
        return false
    }

    func makeWindow() {
        let conf = WKWebViewConfiguration()
        conf.mediaTypesRequiringUserActionForPlayback = [] // the game starts with music
        web = WKWebView(frame: .zero, configuration: conf)
        web.navigationDelegate = self
        web.setValue(false, forKey: "drawsBackground") // no white flash
        window = Window(contentRect: NSRect(x: 0, y: 0, width: 1240, height: 860),
                        styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "Polymath"
        window.appearance = NSAppearance(named: .darkAqua)
        window.backgroundColor = NSColor(red: 0.04, green: 0.04, blue: 0.07, alpha: 1)
        window.minSize = NSSize(width: 360, height: 480)
        window.isReleasedWhenClosed = false
        window.delegate = self
        window.contentView = web
        window.center()
        window.setFrameAutosaveName("Polymath")
        window.makeKeyAndOrderFront(nil)
        window.makeFirstResponder(web)
        NSApp.activate(ignoringOtherApps: true)
    }

    func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError error: Error) {
        let e = error as NSError
        guard e.code != NSURLErrorCancelled, let url = e.userInfo[NSURLErrorFailingURLErrorKey] as? URL else { return }
        let alert = NSAlert()
        alert.messageText = "The game does not answer"
        alert.informativeText = e.localizedDescription
        alert.addButton(withTitle: "Try Again")
        alert.addButton(withTitle: "Quit")
        if alert.runModal() == .alertFirstButtonReturn { web.load(URLRequest(url: url)) } else { NSApp.terminate(nil) }
    }

    func webViewWebContentProcessDidTerminate(_: WKWebView) { web.reload() }

    // Copy and paste work only if there is a menu for them.
    func makeMenu() {
        let bar = NSMenu()
        func menu(_ title: String, _ items: [(String, Selector, String)?]) {
            let m = NSMenu(title: title)
            for item in items {
                if let (name, action, key) = item { m.addItem(withTitle: name, action: action, keyEquivalent: key) } else { m.addItem(.separator()) }
            }
            let top = NSMenuItem()
            top.submenu = m
            bar.addItem(top)
        }
        menu("Polymath", [
            ("About Polymath", #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""), nil,
            ("Hide Polymath", #selector(NSApplication.hide(_:)), "h"), nil,
            ("Quit Polymath", #selector(NSApplication.terminate(_:)), "q"),
        ])
        menu("Edit", [
            ("Undo", Selector(("undo:")), "z"), ("Redo", Selector(("redo:")), "Z"), nil,
            ("Cut", #selector(NSText.cut(_:)), "x"), ("Copy", #selector(NSText.copy(_:)), "c"),
            ("Paste", #selector(NSText.paste(_:)), "v"), ("Select All", #selector(NSText.selectAll(_:)), "a"),
        ])
        menu("Window", [
            ("Minimize", #selector(NSWindow.performMiniaturize(_:)), "m"), ("Zoom", #selector(NSWindow.performZoom(_:)), ""),
            ("Close", #selector(NSWindow.performClose(_:)), "w"),
        ])
        NSApp.mainMenu = bar
    }
}

let app = App()
NSApplication.shared.delegate = app
NSApp.setActivationPolicy(.regular)
NSApp.run()
