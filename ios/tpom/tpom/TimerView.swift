import SwiftUI
import Combine

enum TimerState {
    case idle
    case running
    case paused
    case overtime
    case confirming
}

struct TimerView: View {
    var dataService: DataService

    @State private var timerState: TimerState = .idle
    @State private var selectedHabitId: Int?
    @State private var plannedMinutes = 25
    @State private var remainingSeconds = 25 * 60
    @State private var overtimeSeconds = 0
    @State private var elapsedSeconds = 0
    // The run as it is counted, the habit it is on, and what is left to save.
    @State private var stretches: [Stretch] = []
    @State private var runHabit: Habit?
    @State private var unsaved: FinishedRun?
    @State private var isSaving = false
    @State private var saveError: String?
    @State private var cutText = ""
    @State private var showCutAlert = false
    // Anchor of the current running segment, mirrored to live_state so other
    // devices (and the public website) can derive the clock without per-second writes.
    @State private var segmentStartedAt = Date()
    @State private var segmentBaseElapsed = 0
    @State private var timerCancellable: AnyCancellable?
    @State private var showSignOutAlert = false

    private var selectedHabit: Habit? {
        guard let id = selectedHabitId else {
            return dataService.habits.first
        }
        return dataService.habits.first { $0.id == id }
    }

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()

            VStack(spacing: 0) {
                // Header
                HStack {
                    Text("tpom")
                        .font(.system(.title2, design: .monospaced).bold())
                        .foregroundStyle(Theme.accent)
                    Spacer()
                    Button {
                        showSignOutAlert = true
                    } label: {
                        Image(systemName: "rectangle.portrait.and.arrow.right")
                            .foregroundStyle(Theme.muted)
                    }
                    .alert("Sign Out", isPresented: $showSignOutAlert) {
                        Button("Sign Out", role: .destructive) {
                            dataService.clearData()
                            Task { try? await supabase.auth.signOut() }
                        }
                        Button("Cancel", role: .cancel) {}
                    } message: {
                        Text("Are you sure you want to sign out?")
                    }
                }
                .padding(.horizontal)
                .padding(.top, 8)

                Spacer()

                // Habit selector
                if !dataService.habits.isEmpty && timerState == .idle {
                    Menu {
                        ForEach(dataService.habits) { habit in
                            Button {
                                selectedHabitId = habit.id
                            } label: {
                                Label(habit.name, systemImage: selectedHabitId == habit.id || (selectedHabitId == nil && habit.id == dataService.habits.first?.id) ? "checkmark.circle.fill" : "circle")
                            }
                        }
                    } label: {
                        HStack(spacing: 8) {
                            if let habit = selectedHabit {
                                Circle()
                                    .fill(Color(hex: habit.color))
                                    .frame(width: 10, height: 10)
                                Text(habit.name)
                                    .font(.system(.body, design: .monospaced).weight(.medium))
                                    .foregroundStyle(Theme.fg)
                            }
                            Image(systemName: "chevron.down")
                                .font(.caption)
                                .foregroundStyle(Theme.muted)
                        }
                        .padding(.horizontal, 20)
                        .padding(.vertical, 10)
                        .background(Theme.border.opacity(0.3))
                        .clipShape(Capsule())
                    }
                    .padding(.bottom, 20)
                } else if timerState != .idle, let habit = runHabit {
                    Text(habit.name)
                        .font(.system(.headline, design: .monospaced))
                        .foregroundStyle(Color(hex: habit.color))
                        .padding(.bottom, 20)
                }

                // Timer display with circular progress
                ZStack {
                    // Background ring
                    Circle()
                        .stroke(Theme.border.opacity(0.3), lineWidth: 8)
                        .frame(width: 260, height: 260)

                    // Progress ring
                    Circle()
                        .trim(from: 0, to: progressFraction)
                        .stroke(
                            timerState == .overtime ? Theme.overtime : Theme.accent,
                            style: StrokeStyle(lineWidth: 8, lineCap: .round)
                        )
                        .frame(width: 260, height: 260)
                        .rotationEffect(.degrees(-90))
                        .animation(.linear(duration: 0.5), value: progressFraction)

                    // Time display
                    VStack(spacing: 6) {
                        if timerState == .overtime {
                            Text("OVERTIME")
                                .font(.system(size: 12, weight: .bold, design: .monospaced))
                                .foregroundStyle(Theme.overtime)
                                .tracking(3)
                        }

                        Text(timeString)
                            .font(.system(size: 58, weight: .medium, design: .monospaced))
                            .foregroundStyle(timerState == .overtime ? Theme.overtime : Theme.fg)

                        if timerState == .confirming {
                            Text("save session?")
                                .font(.system(size: 13, design: .monospaced))
                                .foregroundStyle(Theme.muted)
                        } else if timerState == .paused {
                            Text("PAUSED")
                                .font(.system(size: 12, weight: .bold, design: .monospaced))
                                .foregroundStyle(Theme.warning)
                                .tracking(3)
                        }
                    }
                }
                .padding(.vertical, 20)

                if let saveError {
                    Text(saveError)
                        .font(.system(size: 13, design: .monospaced))
                        .foregroundStyle(Theme.overtime)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 32)
                }

                // Time adjustment (idle only)
                if timerState == .idle {
                    HStack(spacing: 40) {
                        Button {
                            adjustTime(by: -5)
                        } label: {
                            Image(systemName: "minus.circle.fill")
                                .font(.title)
                                .foregroundStyle(Theme.muted)
                        }

                        Button {
                            adjustTime(by: 5)
                        } label: {
                            Image(systemName: "plus.circle.fill")
                                .font(.title)
                                .foregroundStyle(Theme.muted)
                        }
                    }
                    .padding(.bottom, 24)
                }

                Spacer()

                // Controls
                controlButtons
                    .padding(.bottom, 40)
            }
        }
        .alert("Overlapping session", isPresented: $showCutAlert) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(cutText)
        }
    }

    // MARK: - Controls

    @ViewBuilder
    private var controlButtons: some View {
        switch timerState {
        case .idle:
            Button {
                startTimer()
            } label: {
                Label("Start", systemImage: "play.fill")
                    .font(.headline)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 16)
                    .background(Theme.accent)
                    .foregroundStyle(Theme.bg)
                    .clipShape(RoundedRectangle(cornerRadius: 14))
            }
            .disabled(selectedHabit == nil)
            .padding(.horizontal, 48)

        case .running, .overtime:
            HStack(spacing: 16) {
                Button {
                    pauseTimer()
                } label: {
                    Label("Pause", systemImage: "pause.fill")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.warning)
                        .foregroundStyle(Theme.bg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }

                Button {
                    stopTimer()
                } label: {
                    Label("Stop", systemImage: "stop.fill")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.overtime)
                        .foregroundStyle(Theme.bg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }
            }
            .padding(.horizontal, 32)

        case .paused:
            HStack(spacing: 16) {
                Button {
                    resumeTimer()
                } label: {
                    Label("Resume", systemImage: "play.fill")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.accent)
                        .foregroundStyle(Theme.bg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }

                Button {
                    stopTimer()
                } label: {
                    Label("Stop", systemImage: "stop.fill")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.overtime)
                        .foregroundStyle(Theme.bg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }
            }
            .padding(.horizontal, 32)

        case .confirming:
            HStack(spacing: 16) {
                Button {
                    guard !isSaving else { return }
                    isSaving = true
                    saveError = nil
                    Task { await saveSession() }
                } label: {
                    Label("Save", systemImage: "checkmark")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.success)
                        .foregroundStyle(Theme.bg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }

                Button {
                    discardSession()
                } label: {
                    Label("Discard", systemImage: "xmark")
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 16)
                        .background(Theme.border)
                        .foregroundStyle(Theme.fg)
                        .clipShape(RoundedRectangle(cornerRadius: 14))
                }
            }
            .padding(.horizontal, 32)
            .disabled(isSaving)
            .opacity(isSaving ? 0.5 : 1)
        }
    }

    // MARK: - Timer Logic

    private var progressFraction: CGFloat {
        let total = Double(plannedMinutes * 60)
        guard total > 0 else { return 0 }
        switch timerState {
        case .idle:
            return 1.0
        case .running, .paused:
            return CGFloat(Double(plannedMinutes * 60 - remainingSeconds) / total)
        case .overtime:
            // Pulse between 0.9 and 1.0 based on overtime seconds
            return 1.0
        case .confirming:
            return 1.0
        }
    }

    private var timeString: String {
        if timerState == .overtime {
            let mins = overtimeSeconds / 60
            let secs = overtimeSeconds % 60
            return String(format: "+%02d:%02d", mins, secs)
        } else {
            let display = max(remainingSeconds, 0)
            let mins = display / 60
            let secs = display % 60
            return String(format: "%02d:%02d", mins, secs)
        }
    }

    private func adjustTime(by minutes: Int) {
        plannedMinutes = max(5, min(120, plannedMinutes + minutes))
        remainingSeconds = plannedMinutes * 60
    }

    private func startTimer() {
        let now = Date()
        stretches = [Stretch(at: now)]
        runHabit = selectedHabit
        segmentStartedAt = now
        segmentBaseElapsed = 0
        remainingSeconds = plannedMinutes * 60
        elapsedSeconds = 0
        overtimeSeconds = 0
        timerState = .running
        startTicking()
        if let habit = selectedHabit {
            Task { await dataService.startLiveState(habitId: habit.id, plannedMinutes: plannedMinutes, startedAt: now) }
        }
    }

    private func pauseTimer() {
        timerState = .paused
        timerCancellable?.cancel()
        let base = elapsedSeconds
        Task { await dataService.patchLiveState(state: "paused", startedAt: nil, elapsedBase: base) }
    }

    private func resumeTimer() {
        let now = Date()
        segmentStartedAt = now
        segmentBaseElapsed = elapsedSeconds
        stretches.append(Stretch(at: now))
        let isOver = remainingSeconds <= 0
        timerState = isOver ? .overtime : .running
        startTicking()
        let state = isOver ? "overtime" : "running"
        let base = elapsedSeconds
        Task { await dataService.patchLiveState(state: state, startedAt: now, elapsedBase: base) }
    }

    private func stopTimer() {
        timerCancellable?.cancel()
        timerState = .confirming
        // The run is over; clear the published live state (session save is separate).
        Task { await dataService.clearLiveState() }
    }

    private func startTicking() {
        timerCancellable?.cancel()
        timerCancellable = Timer.publish(every: 1, on: .main, in: .common)
            .autoconnect()
            .sink { _ in
                tick()
            }
    }

    private func tick() {
        elapsedSeconds += 1
        stretches.count(at: Date(), overtime: timerState == .overtime)
        if timerState == .overtime {
            overtimeSeconds += 1
        } else {
            remainingSeconds = max(remainingSeconds - 1, 0)
        }
        // A run stops by itself at the longest a session may be.
        if elapsedSeconds >= maxSessionSeconds {
            stopTimer()
        } else if timerState == .running && remainingSeconds == 0 {
            timerState = .overtime
            // Continuous clock across the boundary: keep the same anchor.
            let start = segmentStartedAt
            let base = segmentBaseElapsed
            Task { await dataService.patchLiveState(state: "overtime", startedAt: start, elapsedBase: base) }
        }
        // Heartbeat while active so other devices don't treat the row as stale.
        if (timerState == .running || timerState == .overtime) && elapsedSeconds % 60 == 0 {
            Task { await dataService.heartbeatLiveState() }
        }
    }

    /// The timer goes back to the start only once the run is stored.
    private func saveSession() async {
        defer { isSaving = false }
        guard let habit = runHabit else { return }

        var run = unsaved ?? FinishedRun(
            plannedMinutes: plannedMinutes,
            completed: elapsedSeconds >= plannedMinutes * 60,
            parts: splitAtPauses(stretches, habitId: habit.id, name: habit.name)
                .map { FinishedRun.Part(whole: $0, pieces: [$0]) })
        do {
            let messages = try await dataService.save(&run)
            resetTimer()
            if !messages.isEmpty {
                cutText = messages.joined(separator: "\n\n")
                showCutAlert = true
            }
        } catch {
            unsaved = run
            saveError = error.localizedDescription
        }
    }

    private func discardSession() {
        resetTimer()
    }

    private func resetTimer() {
        timerCancellable?.cancel()
        timerState = .idle
        remainingSeconds = plannedMinutes * 60
        elapsedSeconds = 0
        overtimeSeconds = 0
        unsaved = nil
        saveError = nil
    }
}
