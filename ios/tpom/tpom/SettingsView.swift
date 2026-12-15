import SwiftUI

struct SettingsView: View {
    var dataService: DataService
    @State private var leeway = AppSettings.leewayDaysPerWeek

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()

            ScrollView {
                VStack(spacing: 0) {
                    // Header
                    HStack {
                        Text("Settings")
                            .font(.title2.bold())
                            .foregroundStyle(Theme.accent)
                        Spacer()
                    }
                    .padding(.horizontal)
                    .padding(.top, 8)
                    .padding(.bottom, 24)

                    VStack(spacing: 20) {
                        leewayCard
                        streakHabitsCard
                    }

                    Spacer()
                }
            }
        }
        .onAppear { leeway = AppSettings.leewayDaysPerWeek }
    }

    // MARK: - Leeway

    private var leewayCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Streak Leeway")
                .font(.headline)
                .foregroundStyle(Theme.accent)

            Text("Days per week you can miss without breaking your streak. They keep it alive but do not add to it.")
                .font(.caption)
                .foregroundStyle(Theme.muted)

            HStack(spacing: 20) {
                Button {
                    if leeway > 0 {
                        leeway -= 1
                        Task { await dataService.saveLeeway(leeway) }
                    }
                } label: {
                    Image(systemName: "minus.circle")
                        .font(.title2)
                        .foregroundStyle(leeway > 0 ? Theme.accent : Theme.muted)
                }
                .disabled(leeway == 0)

                Text("\(leeway)")
                    .font(.system(size: 32, weight: .bold, design: .monospaced))
                    .foregroundStyle(Theme.accent)
                    .frame(minWidth: 40)

                Button {
                    if leeway < 7 {
                        leeway += 1
                        Task { await dataService.saveLeeway(leeway) }
                    }
                } label: {
                    Image(systemName: "plus.circle")
                        .font(.title2)
                        .foregroundStyle(leeway < 7 ? Theme.accent : Theme.muted)
                }
                .disabled(leeway == 7)

                Spacer()

                Text(leewayDescription)
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
                    .multilineTextAlignment(.trailing)
            }
        }
        .padding(16)
        .background(Theme.border.opacity(0.3))
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .padding(.horizontal)
    }

    private var leewayDescription: String {
        if leeway == 0 { return "Study\nevery day" }
        if leeway == 7 { return "Never\nbreaks" }
        return "Study\n\(7 - leeway)/7 days"
    }

    // MARK: - Counts toward streak

    private var streakHabitsCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Counts Toward Streak")
                .font(.headline)
                .foregroundStyle(Theme.accent)

            Text("Only time on checked habits counts toward a streak day.")
                .font(.caption)
                .foregroundStyle(Theme.muted)

            if dataService.habits.isEmpty {
                Text("No habits.")
                    .font(.caption)
                    .foregroundStyle(Theme.muted)
                    .padding(.top, 4)
            } else {
                VStack(spacing: 8) {
                    ForEach(dataService.habits) { habit in
                        habitRow(habit)
                    }
                }
                .padding(.top, 4)
            }
        }
        .padding(16)
        .background(Theme.border.opacity(0.3))
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .padding(.horizontal)
    }

    private func habitRow(_ habit: Habit) -> some View {
        Button {
            Task {
                await dataService.setHabitCountsForStreak(
                    id: habit.id,
                    counts: !habit.countsForStreak
                )
            }
        } label: {
            HStack(spacing: 12) {
                Image(systemName: habit.countsForStreak ? "checkmark.square.fill" : "square")
                    .font(.title3)
                    .foregroundStyle(habit.countsForStreak ? Theme.accent : Theme.muted)
                Text(habit.name)
                    .foregroundStyle(Theme.fg)
                Spacer()
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
