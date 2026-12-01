import SwiftUI
import UIKit
import Combine

/// Tracks the *physical* device orientation from the accelerometer
/// (`UIDevice.orientation`), which reports landscape even under Portrait
/// Orientation Lock. The focus clock is forced on regardless of orientation; this
/// only refines *which* landscape side to rotate to so the clock matches how the
/// phone is held. `current` already maps device orientation to the matching
/// *interface* side (the two are inverted).
@MainActor
final class OrientationObserver: ObservableObject {
    enum Orientation: Equatable { case portrait, landscapeLeft, landscapeRight }

    @Published private(set) var current: Orientation = .portrait
    private var cancellable: AnyCancellable?

    var isLandscape: Bool { current != .portrait }
    var interfaceMask: UIInterfaceOrientationMask {
        switch current {
        case .portrait:       return .portrait
        case .landscapeLeft:  return .landscapeLeft
        case .landscapeRight: return .landscapeRight
        }
    }

    init() {
        UIDevice.current.beginGeneratingDeviceOrientationNotifications()
        cancellable = NotificationCenter.default
            .publisher(for: UIDevice.orientationDidChangeNotification)
            .sink { [weak self] _ in self?.refresh() }
        refresh()
    }

    deinit {
        UIDevice.current.endGeneratingDeviceOrientationNotifications()
    }

    private func refresh() {
        switch UIDevice.current.orientation {
        // Device and interface landscape are inverted: rotating the device left
        // means the content must present landscapeRight to stay upright.
        case .landscapeLeft:  current = .landscapeRight
        case .landscapeRight: current = .landscapeLeft
        case .portrait, .portraitUpsideDown: current = .portrait
        default: break // faceUp / faceDown / unknown — keep the last reading
        }
    }
}

struct ContentView: View {
    @State private var dataService = DataService()
    @StateObject private var orientation = OrientationObserver()
    @State private var selectedTab = 0
    @State private var staleCheck = Date()   // forces periodic re-eval of staleness
    @Environment(\.scenePhase) private var scenePhase

    // Slow cadence (30s): a silent background refresh of sessions/habits/todos so a
    // stalled socket can't leave those tables minutes stale. live_state itself is now
    // covered every second by clockPollTicker below, so this no longer gates how fast
    // a remote run is discovered.
    private let staleTicker = Timer.publish(every: 30, on: .main, in: .common).autoconnect()

    // Fast cadence (1 Hz), running whenever the app is foregrounded — NOT gated on a
    // clock already being on screen, so it also *discovers* a run the realtime push
    // missed and keeps the row fresh against the 150s stale gate. iOS realtime routinely
    // stalls once the socket goes idle, so this pull is the reliable path that makes a
    // terminal start/pause/stop/overtime appear within a second. One single-row GET per
    // second (foreground only) is intentionally cheap.
    private let clockPollTicker = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    /// The active, non-stale live timer to present, or nil.
    private var activeLive: LiveState? {
        _ = staleCheck   // tie computed value to the ticker so it refreshes
        guard let ls = dataService.liveState, ls.active, ls.state != "idle", !isStale(ls) else { return nil }
        return ls
    }

    /// A live timer started on the *terminal*. When one is running we take over the
    /// phone with the immersive horizontal clock automatically — forcing the interface
    /// to landscape regardless of physical orientation or rotation lock. Timers started
    /// on the phone are excluded: they're controlled in TimerView, which would be
    /// unreachable behind the display-only clock.
    private var remoteLive: LiveState? {
        guard let ls = activeLive, ls.source == "terminal" else { return nil }
        return ls
    }

    var body: some View {
        ZStack {
            tabView

            if let live = remoteLive {
                FocusClockView(live: live, habit: habit(for: live))
                    .transition(.opacity)
                    .zIndex(1)
            }
        }
        .animation(.easeInOut(duration: 0.25), value: remoteLive != nil)
        .task {
            await dataService.fetchAll()
            await dataService.startRealtime()
        }
        .onChange(of: scenePhase) { _, newPhase in
            Task {
                if newPhase == .active {
                    await dataService.fetchAll()
                    await dataService.startRealtime()
                } else if newPhase == .background {
                    dataService.stopRealtime()
                }
            }
        }
        .onChange(of: remoteLive != nil) { _, _ in applyOrientationLock() }
        .onChange(of: orientation.current) { _, _ in applyOrientationLock() }
        .onReceive(staleTicker) { tick in
            staleCheck = tick   // re-arm staleness eval even when no new row arrives
            // Background safety net for a stalled/dropped websocket. Refresh ALL
            // tables, not just live_state: sessions/habits/todos have no other
            // poll, so without this a session finished on the terminal stays
            // stale on the phone until a background→foreground cycle (the old
            // minutes-to-indefinite lag). This caps that at ~30s. Silent (no
            // spinner) and keeps the user's currently-viewed Todo date.
            guard scenePhase == .active else { return }
            Task { await dataService.refreshAllSilently() }
        }
        .onReceive(clockPollTicker) { tick in
            // Poll live_state every second while foregrounded — UNCONDITIONALLY, not
            // just while a clock is already on screen. iOS realtime routinely stalls
            // once the socket goes idle, so a push (start/heartbeat) can simply never
            // arrive; this 1 Hz pull is what reliably makes a terminal run appear, and
            // stay fresh, within a second instead of waiting on the next transition.
            // It also re-arms the staleness check against a freshly-pulled updated_at,
            // so a genuinely running terminal can't trip the 150s stale gate (which is
            // what hid the clock mid-run) while a crashed one still expires. One
            // single-row GET per second, foreground only — intentionally cheap.
            guard scenePhase == .active else { return }
            staleCheck = tick
            Task { await dataService.fetchLiveState() }
        }
    }

    private var tabView: some View {
        TabView(selection: $selectedTab) {
            TimerView(dataService: dataService)
                .tabItem { Label("Timer", systemImage: "timer") }
                .tag(0)

            TodoView(dataService: dataService)
                .tabItem { Label("Todo", systemImage: "checklist") }
                .tag(1)

            StatsView(dataService: dataService)
                .tabItem { Label("Stats", systemImage: "chart.bar") }
                .tag(2)

            HabitsListView(dataService: dataService)
                .tabItem { Label("Habits", systemImage: "list.bullet") }
                .tag(3)

            LogView(dataService: dataService)
                .tabItem { Label("Log", systemImage: "clock.arrow.circlepath") }
                .tag(4)

            SettingsView(dataService: dataService)
                .tabItem { Label("Settings", systemImage: "gearshape") }
                .tag(5)
        }
        .tint(Theme.accent)
    }

    private func habit(for live: LiveState) -> Habit? {
        guard let id = live.habitId else { return nil }
        return dataService.habits.first { $0.id == id }
    }

    /// Only running/overtime rows can go stale; paused is intentionally frozen.
    private func isStale(_ ls: LiveState) -> Bool {
        guard ls.state == "running" || ls.state == "overtime" else { return false }
        guard let updated = parseDate(ls.updatedAt) else { return false }
        return Date().timeIntervalSince(updated) > 150
    }

    private func parseDate(_ str: String?) -> Date? {
        guard let str else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: str) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: str)
    }

    /// Force the interface to landscape whenever a terminal-started timer is live —
    /// regardless of how the phone is physically held or whether Portrait Orientation
    /// Lock is on. Restricting the supported orientations to landscape is what
    /// overrides the rotation lock (iOS rotates a screen that supports only landscape).
    private func applyOrientationLock() {
        let forceLandscape = remoteLive != nil
        AppDelegate.orientationMask = forceLandscape ? .landscape : .portrait
        guard let scene = UIApplication.shared.connectedScenes
            .first(where: { $0.activationState == .foregroundActive }) as? UIWindowScene else { return }
        // Prefer the side matching how the phone is held; fall back to landscapeRight
        // when the accelerometer reads portrait/flat (it still shows, just a fixed side).
        let target: UIInterfaceOrientationMask = forceLandscape
            ? (orientation.isLandscape ? orientation.interfaceMask : .landscapeRight)
            : .portrait
        scene.requestGeometryUpdate(.iOS(interfaceOrientations: target))
        scene.keyWindow?.rootViewController?.setNeedsUpdateOfSupportedInterfaceOrientations()
    }
}
