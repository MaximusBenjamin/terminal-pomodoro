import Foundation

/// Lightweight Supabase client for widget extensions.
/// Uses URLSession directly — no Supabase SDK dependency.
enum WidgetAPIClient {
    private static let supabaseURL = "https://dqnvsgtksqhbrmqchlds.supabase.co"
    private static let supabaseKey = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJzdXBhYmFzZSIsInJlZiI6ImRxbnZzZ3Rrc3FoYnJtcWNobGRzIiwicm9sZSI6ImFub24iLCJpYXQiOjE3NzUxNjQxNDMsImV4cCI6MjA5MDc0MDE0M30.ew7OMJlZQDdpi1d7Mfe6s7kcA6wuNtAIZxFGNdVBxjw"

    /// Fetch fresh data from Supabase and build a WidgetSnapshot.
    /// Returns nil if auth token is missing or requests fail.
    ///
    /// The widget is read-only on auth: it uses the access token written by the
    /// main app and never refreshes it. Supabase rotates refresh tokens on every
    /// use, so refreshing here would invalidate the main app's refresh token and
    /// log the user out. If the access token is expired, the widget shows its
    /// last-known snapshot and waits for the app to refresh on its next run.
    static func fetchSnapshot() async -> WidgetSnapshot? {
        guard let token = WidgetDataStore.loadToken() else { return nil }
        return await fetchWithToken(token.accessToken)
    }

    private static func fetchWithToken(_ accessToken: String) async -> WidgetSnapshot? {
        async let habitsResult = fetchJSON([Habit].self, path: "/rest/v1/habits?archived=eq.false&order=name", token: accessToken)
        async let sessionsResult = try? everySession { after in
            guard let page = await fetchJSON([Session].self, path: "/rest/v1/sessions?id=gt.\(after)&order=id&limit=1000", token: accessToken)
            else { throw URLError(.badServerResponse) }
            return page
        }

        guard let habits = await habitsResult, let sessions = await sessionsResult else { return nil }

        return buildSnapshot(habits: habits, sessions: sessions)
    }

    private static func fetchJSON<T: Decodable>(_ type: T.Type, path: String, token: String) async -> T? {
        guard let url = URL(string: supabaseURL + path) else { return nil }
        var request = URLRequest(url: url)
        request.setValue(supabaseKey, forHTTPHeaderField: "apikey")
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")

        guard let (data, response) = try? await URLSession.shared.data(for: request),
              let http = response as? HTTPURLResponse,
              http.statusCode == 200 else {
            return nil
        }

        let decoder = JSONDecoder()
        return try? decoder.decode(type, from: data)
    }

    // MARK: - Build snapshot from raw data

    private static func buildSnapshot(habits: [Habit], sessions: [Session]) -> WidgetSnapshot {
        let calendar = Calendar.current
        let now = Date()

        // Today hours (4AM boundary)
        let todayComp = effectiveDate(now)
        let todayHours = sessions.reduce(0.0) { acc, s in
            guard let d = parseDate(s.startTime), effectiveDate(d) == todayComp else { return acc }
            return acc + Double(s.actualSeconds)
        } / 3600.0

        // Week hours
        let shifted = calendar.date(byAdding: .hour, value: -4, to: now)!
        let weekday = calendar.component(.weekday, from: shifted)
        let daysFromMonday = (weekday == 1) ? 6 : weekday - 2
        let mondayShifted = calendar.date(byAdding: .day, value: -daysFromMonday, to: shifted)!
        let mondayStart = calendar.startOfDay(for: mondayShifted)
        let mondayCutoff = calendar.date(byAdding: .hour, value: 4, to: mondayStart)!
        let weekHours = sessions.reduce(0.0) { acc, s in
            guard let d = parseDate(s.startTime), d >= mondayCutoff else { return acc }
            return acc + Double(s.actualSeconds)
        } / 3600.0

        // All time
        let allTimeHours = sessions.reduce(0.0) { $0 + Double($1.actualSeconds) } / 3600.0

        // Daily hours for heatmap
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"
        var dayMap: [String: Double] = [:]
        for session in sessions {
            guard let date = parseDate(session.startTime) else { continue }
            let comp = effectiveDate(date)
            if let day = calendar.date(from: comp) {
                let key = formatter.string(from: day)
                dayMap[key, default: 0] += Double(session.actualSeconds) / 3600.0
            }
        }
        // Anchor the 365-day range on the effective day (4 AM boundary), not raw
        // now, so the "today" cell matches the effective-day buckets before 4 AM.
        let rangeEnd = calendar.date(from: effectiveDate(now)) ?? now
        var dailyHours: [DailyEntry] = []
        for offset in (0..<365).reversed() {
            if let date = calendar.date(byAdding: .day, value: -offset, to: rangeEnd) {
                let key = formatter.string(from: date)
                dailyHours.append(DailyEntry(date: key, hours: dayMap[key] ?? 0))
            }
        }

        // Week by habit
        var habitDays: [Int: [Double]] = [:]
        for session in sessions {
            guard let date = parseDate(session.startTime), date >= mondayCutoff else { continue }
            let shiftedDate = calendar.date(byAdding: .hour, value: -4, to: date)!
            let wd = calendar.component(.weekday, from: shiftedDate)
            let dayIndex = (wd == 1) ? 6 : wd - 2
            if habitDays[session.habitId] == nil {
                habitDays[session.habitId] = Array(repeating: 0.0, count: 7)
            }
            habitDays[session.habitId]![dayIndex] += Double(session.actualSeconds) / 3600.0
        }
        // Include ALL habits, even those with no sessions this week
        let weekByHabit = habits.map { habit -> HabitWeek in
            let daily = habitDays[habit.id] ?? Array(repeating: 0.0, count: 7)
            return HabitWeek(habitName: habit.name, color: habit.color, daily: daily)
        }.sorted { $0.habitName < $1.habitName }

        return WidgetSnapshot(
            dailyHours: dailyHours,
            weekByHabit: weekByHabit,
            todayHours: todayHours,
            weekHours: weekHours,
            allTimeHours: allTimeHours,
            updatedAt: now
        )
    }

    private static func effectiveDate(_ date: Date) -> DateComponents {
        let shifted = Calendar.current.date(byAdding: .hour, value: -4, to: date)!
        return Calendar.current.dateComponents([.year, .month, .day], from: shifted)
    }

    private static func parseDate(_ str: String) -> Date? {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: str) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: str)
    }
}
