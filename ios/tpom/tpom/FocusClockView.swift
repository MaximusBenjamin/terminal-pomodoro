import SwiftUI
import Combine
import UIKit

/// Immersive, landscape clock that automatically takes over the screen while a
/// pomodoro is running on the paired terminal. It is display-only: the run is
/// controlled from the terminal. The clock ticks smoothly off a local 1 Hz timer,
/// deriving the time from the live_state anchor (startedAt + elapsedBaseSeconds),
/// so it stays correct even though the row is only written on state transitions.
struct FocusClockView: View {
    let live: LiveState
    let habit: Habit?

    @State private var now = Date()
    // The 1 Hz clock MUST be @State, not a plain `let`. ContentView re-pulls
    // live_state every second and hands this view a fresh `live` value, which
    // re-initializes the struct. A `let` publisher would be rebuilt on every such
    // re-init, so `.onReceive` would resubscribe to a brand-new 1-second timer
    // each second and it could never fire — the clock would freeze between polls
    // and only lurch forward on the rare second the timer survived. @State is
    // tied to view identity (stable while a remote run is on screen), so the
    // subscription persists and `now` advances every second, fully independent of
    // how often the row is polled.
    @State private var ticker = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()

            HStack(spacing: 64) {
                clockRing
                infoColumn
            }
            .padding(.horizontal, 56)
        }
        .onReceive(ticker) { now = $0 }
        .statusBarHidden()
        // Keep the screen awake while the clock is the focus of the screen — a
        // synced terminal session is meant to be glanceable, and letting the phone
        // auto-lock would background the app, drop realtime, and hide the clock.
        .onAppear { UIApplication.shared.isIdleTimerDisabled = true }
        .onDisappear { UIApplication.shared.isIdleTimerDisabled = false }
    }

    // MARK: - Pieces

    private var clockRing: some View {
        ZStack {
            Circle()
                .stroke(Theme.border.opacity(0.3), lineWidth: 12)

            Circle()
                .trim(from: 0, to: progress)
                .stroke(accent, style: StrokeStyle(lineWidth: 12, lineCap: .round))
                .rotationEffect(.degrees(-90))
                .animation(.linear(duration: 0.4), value: progress)

            Text(timeText)
                .font(.system(size: 72, weight: .semibold, design: .monospaced))
                .monospacedDigit()
                .foregroundStyle(isOvertime ? Theme.success : Theme.fg)
        }
        .frame(width: 280, height: 280)
    }

    private var infoColumn: some View {
        VStack(alignment: .leading, spacing: 18) {
            Text(phaseText)
                .font(.system(size: 16, weight: .bold, design: .monospaced))
                .tracking(4)
                .foregroundStyle(accent)

            HStack(spacing: 10) {
                Circle()
                    .fill(habitColor)
                    .frame(width: 14, height: 14)
                Text(habitName)
                    .font(.system(size: 32, weight: .medium, design: .monospaced))
                    .foregroundStyle(habitColor)
            }

            if live.source == "terminal" {
                Label("synced from terminal", systemImage: "terminal")
                    .font(.system(size: 13, design: .monospaced))
                    .foregroundStyle(Theme.muted)
            }
        }
    }

    // MARK: - Derived clock (the cross-platform live_state contract)

    private var plannedSecs: Int { max(1, live.plannedMinutes * 60) }

    private var liveElapsed: Int {
        switch live.state {
        case "running", "overtime":
            guard let start = parseDate(live.startedAt) else { return live.elapsedBaseSeconds }
            return live.elapsedBaseSeconds + max(0, Int(now.timeIntervalSince(start)))
        default: // paused / idle
            return live.elapsedBaseSeconds
        }
    }

    private var isOvertime: Bool { live.state == "overtime" || liveElapsed >= plannedSecs }
    private var isPaused: Bool { live.state == "paused" }
    private var remaining: Int { max(0, plannedSecs - liveElapsed) }

    private var progress: CGFloat {
        isOvertime ? 1 : CGFloat(min(1, max(0, Double(liveElapsed) / Double(plannedSecs))))
    }

    private var timeText: String {
        // Overtime mirrors the desktop: keep showing the *total* elapsed time
        // (e.g. 27:00 for a 26-minute block run one minute over) rather than a
        // "+overtime" delta — going over is expected, not an error to flag.
        let secs = isOvertime ? liveElapsed : remaining
        return String(format: "%02d:%02d", secs / 60, secs % 60)
    }

    private var accent: Color {
        // Green (not red) in overtime: matches the desktop and signals that
        // running over the planned block is valid, not a failure.
        if isOvertime { return Theme.success }
        if isPaused { return Theme.warning }
        return Theme.accent
    }

    private var phaseText: String { isPaused ? "PAUSED" : (isOvertime ? "OVERTIME" : "FOCUS") }
    private var habitColor: Color { habit.map { Color(hex: $0.color) } ?? Theme.accent }
    private var habitName: String { habit?.name ?? "focus" }

    private func parseDate(_ str: String?) -> Date? {
        guard let str else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: str) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: str)
    }
}
