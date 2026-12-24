import SwiftUI
import Supabase

struct SessionFormView: View {
    var dataService: DataService
    var editing: SessionWithHabit?

    @Environment(\.dismiss) private var dismiss

    @State private var selectedHabitId: Int = 0
    @State private var sessionDate: Date = Date()
    @State private var startTime: Date = Date()
    @State private var durationHours: Int = 0
    @State private var durationMinutes: Int = 25
    @State private var isSaving = false
    @State private var saveError: String?
    @State private var unanswered = false // a try got no answer and may have arrived
    // What the form showed for the session being edited.
    @State private var shownHours = 0
    @State private var shownMinutes = 0
    @State private var shownStart: Date?

    private var isEditing: Bool { editing != nil }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if dataService.habits.isEmpty {
                        Text("No habits available")
                            .foregroundStyle(Theme.muted)
                    } else {
                        Picker("Habit", selection: $selectedHabitId) {
                            ForEach(dataService.habits) { habit in
                                HStack(spacing: 8) {
                                    Circle()
                                        .fill(Color(hex: habit.color))
                                        .frame(width: 8, height: 8)
                                    Text(habit.name)
                                }
                                .tag(habit.id)
                            }
                        }
                        .pickerStyle(.menu)
                        .foregroundStyle(Theme.fg)
                        .tint(Theme.accent)
                    }
                } header: {
                    Text("Habit")
                        .foregroundStyle(Theme.muted)
                }
                .listRowBackground(Theme.border.opacity(0.2))

                Section {
                    DatePicker(
                        "Date",
                        selection: $sessionDate,
                        displayedComponents: .date
                    )
                    .foregroundStyle(Theme.fg)
                    .tint(Theme.accent)

                    DatePicker(
                        "Start Time",
                        selection: $startTime,
                        displayedComponents: .hourAndMinute
                    )
                    .foregroundStyle(Theme.fg)
                    .tint(Theme.accent)
                } header: {
                    Text("When")
                        .foregroundStyle(Theme.muted)
                }
                .listRowBackground(Theme.border.opacity(0.2))

                Section {
                    Stepper(
                        "Hours: \(durationHours)",
                        value: $durationHours,
                        in: 0...max(2, shownHours)
                    )
                    .foregroundStyle(Theme.fg)

                    Stepper(
                        "Minutes: \(durationMinutes)",
                        value: $durationMinutes,
                        in: 0...55,
                        step: 5
                    )
                    .foregroundStyle(Theme.fg)

                    HStack {
                        Text("Total")
                            .foregroundStyle(Theme.muted)
                        Spacer()
                        Text(formattedDuration)
                            .foregroundStyle(Theme.accent)
                            .fontWeight(.medium)
                    }
                } header: {
                    Text("Duration")
                        .foregroundStyle(Theme.muted)
                }
                .listRowBackground(Theme.border.opacity(0.2))

                if let message = lengthError ?? saveError {
                    Section {
                        Text(message)
                            .foregroundStyle(Theme.overtime)
                    }
                    .listRowBackground(Theme.border.opacity(0.2))
                }
            }
            .scrollContentBackground(.hidden)
            .background(Theme.bg)
            .navigationTitle(isEditing ? "Edit Session" : "Add Session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarColorScheme(.dark, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        dismiss()
                    }
                    .foregroundStyle(Theme.muted)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") {
                        save()
                    }
                    .fontWeight(.semibold)
                    .foregroundStyle(Theme.accent)
                    .disabled(isSaving || selectedHabitId == 0 || lengthError != nil)
                }
            }
            .onAppear {
                prefill()
            }
        }
        .presentationBackground(Theme.bg)
    }

    // MARK: - Computed

    private var formattedDuration: String {
        let totalMinutes = durationHours * 60 + durationMinutes
        if durationHours > 0 {
            return "\(durationHours)h \(durationMinutes)m"
        } else {
            return "\(totalMinutes)m"
        }
    }

    /// The length to store. Untouched steppers keep the exact length of the
    /// edited session, which they show only roughly.
    private var actualSeconds: Int {
        if let editing, durationHours == shownHours, durationMinutes == shownMinutes {
            return editing.session.actualSeconds
        }
        return durationHours * 3600 + durationMinutes * 60
    }

    /// At most 2 hours, except an older session whose length is not changed.
    private var lengthError: String? {
        if actualSeconds == editing?.session.actualSeconds || (1...maxSessionSeconds).contains(actualSeconds) {
            return nil
        }
        return "A session lasts 1 second to 2 hours. Enter longer study as separate sessions."
    }

    // MARK: - Prefill

    private func prefill() {
        // Default to first habit if none selected
        if selectedHabitId == 0, let first = dataService.habits.first {
            selectedHabitId = first.id
        }

        guard let editing else { return }

        selectedHabitId = editing.session.habitId

        // Parse startTime ISO8601 string
        let parsed = parseISO8601(editing.session.startTime)
        sessionDate = parsed
        startTime = parsed

        // Calculate duration from actualSeconds
        let total = editing.session.actualSeconds
        durationHours = total / 3600
        durationMinutes = (total % 3600) / 60
        // Round to nearest 5
        let remainder = durationMinutes % 5
        if remainder >= 3 {
            durationMinutes = min(durationMinutes + (5 - remainder), 55)
        } else {
            durationMinutes = durationMinutes - remainder
        }
        shownHours = durationHours
        shownMinutes = durationMinutes
        shownStart = combinedStart
    }

    // MARK: - Save

    private func save() {
        guard !isSaving else { return }
        isSaving = true
        saveError = nil

        let finalDate = combinedStart
        let plannedMinutes = durationHours * 60 + durationMinutes

        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime]
        // An untouched date and time keep the stored start, seconds and all.
        var startTimeString = formatter.string(from: finalDate)
        if let editing, finalDate == shownStart {
            startTimeString = editing.session.startTime
        }

        let newSession = NewSession(
            habitId: selectedHabitId,
            plannedMinutes: plannedMinutes,
            actualSeconds: actualSeconds,
            overtimeSeconds: 0,
            completed: true,
            startTime: startTimeString
        )

        Task {
            do {
                try await dataService.saveForm(newSession, editing: editing?.session, unanswered: unanswered)
                dismiss()
            } catch {
                if !(error is Refusal || error is PostgrestError) { unanswered = true }
                saveError = error.localizedDescription
                isSaving = false
            }
        }
    }

    /// sessionDate's day with startTime's hour and minute.
    private var combinedStart: Date {
        let calendar = Calendar.current
        let dateComponents = calendar.dateComponents([.year, .month, .day], from: sessionDate)
        let timeComponents = calendar.dateComponents([.hour, .minute], from: startTime)

        var combined = DateComponents()
        combined.year = dateComponents.year
        combined.month = dateComponents.month
        combined.day = dateComponents.day
        combined.hour = timeComponents.hour
        combined.minute = timeComponents.minute
        combined.second = 0

        return calendar.date(from: combined) ?? Date()
    }

    // MARK: - Helpers

    private func parseISO8601(_ str: String) -> Date {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: str) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: str) ?? Date()
    }
}
