import Foundation
import Observation
import Supabase
import WidgetKit

@Observable
class DataService {
    var habits: [Habit] = []
    var sessions: [Session] = []
    var todos: [Todo] = []
    var liveState: LiveState?
    var viewingTodoDate: Date = Date()
    var isLoading = false
    var error: String?
    private var realtimeTask: Task<Void, Never>?
    private var realtimeChannel: RealtimeChannelV2?

    init() {
        self.viewingTodoDate = Calendar.current.date(from: effectiveDate(Date())) ?? Date()
    }

    // MARK: - Fetch

    func fetchHabits() async {
        do {
            habits = try await supabase.from("habits")
                .select()
                .eq("archived", value: false)
                .order("name")
                .execute()
                .value
        } catch {
            self.error = friendlyError(error)
        }
    }

    func fetchSessions() async {
        do {
            sessions = try await everySession { after in
                try await supabase.from("sessions")
                    .select()
                    .gt("id", value: after)
                    .order("id")
                    .limit(1000)
                    .execute()
                    .value
            }
        } catch {
            self.error = friendlyError(error)
        }
    }

    func fetchAll() async {
        isLoading = true
        await fetchHabits()
        await fetchSessions()
        await fetchLeeway()
        await fetchLiveState()
        await loadTodos(for: effectiveDay())
        isLoading = false
        writeWidgetSnapshot()
    }

    /// Refresh everything without toggling `isLoading` (no spinner flash). Used by
    /// the periodic safety poll and the realtime catch-up so a stalled/dropped
    /// socket can't leave the UI minutes stale. Unlike `fetchAll()` it keeps the
    /// user's currently-viewed Todo date instead of snapping back to today.
    func refreshAllSilently() async {
        await fetchHabits()
        await fetchSessions()
        await fetchLeeway()
        await fetchLiveState()
        await loadTodos(for: viewingTodoDate)
        writeWidgetSnapshot()
    }

    // MARK: - Live State

    func fetchLiveState() async {
        do {
            let row: LiveState = try await supabase.from("live_state")
                .select()
                .single()
                .execute()
                .value
            // Only publish a genuinely-changed row. This GET runs every second
            // (clockPollTicker), and @Observable fires on every assignment even
            // when the value is identical — reassigning unconditionally would
            // re-render the whole app, and churn the FocusClockView, once a
            // second. Between transitions the terminal only bumps updated_at on
            // its 10s heartbeat, so equality (which includes updated_at, keeping
            // the 150s stale gate fresh) collapses ~9 of every 10 polls to a
            // no-op while still surfacing any real transition within a second.
            if row != self.liveState {
                self.liveState = row
            }
        } catch {
            // Non-fatal: row may not exist yet; keep existing value.
        }
    }

    /// Upsert the live_state row at the start of a run (source: ios), so the
    /// terminal and the public website can reflect this phone-started timer.
    func startLiveState(habitId: Int, plannedMinutes: Int, startedAt: Date) async {
        let body = LiveStateStart(
            habitId: habitId,
            plannedMinutes: plannedMinutes,
            startedAt: iso(startedAt),
            updatedAt: iso(Date())
        )
        do {
            try await supabase.from("live_state")
                .upsert(body)
                .execute()
        } catch {
            // Best-effort: live sync must never disrupt the local timer.
        }
    }

    /// The signed-in user's id, used to scope live_state UPDATEs. The project's
    /// Postgres runs pg_safeupdate, which rejects an UPDATE with no WHERE clause
    /// (HTTP 400), so an unfiltered `.update()` — even though RLS already limits
    /// it to one row — silently fails. Every live_state UPDATE must filter on it.
    private var currentUserId: String? { supabase.auth.currentUser?.id.uuidString }

    /// Patch the run state on a transition. `startedAt` is nil for paused.
    func patchLiveState(state: String, startedAt: Date?, elapsedBase: Int) async {
        guard let uid = currentUserId else { return }
        let body = LiveStatePatch(
            state: state,
            startedAt: startedAt.map(iso),
            elapsedBaseSeconds: elapsedBase,
            active: state != "idle",
            updatedAt: iso(Date())
        )
        do {
            try await supabase.from("live_state")
                .update(body)
                .eq("user_id", value: uid)
                .execute()
        } catch {
            // Best-effort.
        }
    }

    /// Bump updated_at so a running row isn't treated as stale elsewhere.
    func heartbeatLiveState() async {
        guard let uid = currentUserId else { return }
        do {
            try await supabase.from("live_state")
                .update(LiveStateHeartbeat(updatedAt: iso(Date())))
                .eq("user_id", value: uid)
                .execute()
        } catch {
            // Best-effort.
        }
    }

    /// Mark the run finished (idle/inactive).
    func clearLiveState() async {
        guard let uid = currentUserId else { return }
        let body = LiveStatePatch(
            state: "idle",
            startedAt: nil,
            elapsedBaseSeconds: 0,
            active: false,
            updatedAt: iso(Date())
        )
        do {
            try await supabase.from("live_state")
                .update(body)
                .eq("user_id", value: uid)
                .execute()
        } catch {
            // Best-effort.
        }
    }

    private func iso(_ date: Date) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f.string(from: date)
    }

    func fetchLeeway() async {
        do {
            struct Row: Decodable { let leeway_days_per_week: Int }
            let row: Row = try await supabase.from("user_settings")
                .select("leeway_days_per_week")
                .single()
                .execute()
                .value
            AppSettings.leewayDaysPerWeek = row.leeway_days_per_week
        } catch {
            // Non-fatal: keep existing value
        }
        // Separate read: before the profile migration this column does not
        // exist, and that must not stop the leeway from loading.
        do {
            struct MinRow: Decodable { let streak_min_minutes: Int }
            let row: MinRow = try await supabase.from("user_settings")
                .select("streak_min_minutes")
                .single()
                .execute()
                .value
            AppSettings.streakMinMinutes = row.streak_min_minutes
        } catch {
            // Non-fatal: keep existing value
        }
    }

    func saveLeeway(_ leeway: Int) async {
        AppSettings.leewayDaysPerWeek = leeway
        do {
            struct Body: Encodable {
                let leeway_days_per_week: Int
                let updated_at: String
            }
            let formatter = ISO8601DateFormatter()
            let body = Body(leeway_days_per_week: leeway, updated_at: formatter.string(from: Date()))
            try await supabase.from("user_settings")
                .upsert(body)
                .execute()
        } catch {
            // Non-fatal: local value already updated
        }
    }

    // MARK: - Habits

    func addHabit(name: String, color: String) async {
        do {
            try await supabase.from("habits")
                .insert(NewHabit(name: name, color: color))
                .execute()
            await fetchHabits()
            writeWidgetSnapshot()
        } catch {
            self.error = friendlyError(error)
        }
    }

    /// Hides a habit from the lists; its sessions and hours stay. The database
    /// refuses to delete a habit that has sessions.
    func archiveHabit(id: Int) async {
        struct Patch: Encodable { let archived: Bool }
        do {
            try await supabase.from("habits")
                .update(Patch(archived: true))
                .eq("id", value: id)
                .execute()
            await fetchHabits()
            writeWidgetSnapshot()
        } catch {
            self.error = friendlyError(error)
        }
    }

    func setHabitCountsForStreak(id: Int, counts: Bool) async {
        struct Patch: Encodable { let counts_for_streak: Bool }
        do {
            try await supabase.from("habits")
                .update(Patch(counts_for_streak: counts))
                .eq("id", value: id)
                .execute()
            await fetchHabits()
        } catch {
            self.error = friendlyError(error)
        }
    }

    // MARK: - Sessions

    /// Stores what is still free of a finished run, in one request, and returns
    /// what to say about time that was taken. When it throws, the caller keeps
    /// the run and may try again: nothing is then stored twice.
    func save(_ run: inout FinishedRun) async throws -> [String] {
        for attempt in 1... {
            do {
                let stored = try await storedSessions(
                    from: run.parts.map(\.whole.start).min()!,
                    to: run.parts.map(\.whole.end).max()!)
                var rows: [NewSession] = []
                for i in run.parts.indices {
                    let fitted = fit(run.parts[i].pieces, into: stored)
                    run.parts[i].pieces = fitted.pieces
                    run.parts[i].others += fitted.clashes
                    rows += fitted.new.map { piece in
                        NewSession(habitId: piece.habitId, plannedMinutes: run.plannedMinutes,
                                   actualSeconds: piece.seconds, overtimeSeconds: piece.overtime,
                                   completed: run.completed, startTime: iso(piece.start))
                    }
                }
                if !rows.isEmpty {
                    try await supabase.from("sessions").insert(rows).execute()
                }
                break
            } catch let error as PostgrestError where error.hint == "tpom_overlap" && attempt == 1 {
                // Another device saved in between: look again, once.
            }
        }
        await fetchSessions()
        writeWidgetSnapshot()
        return run.parts.filter { !$0.others.isEmpty }.map { part in
            cutMessage(part.whole, saved: part.pieces.reduce(0) { $0 + $1.seconds }, others: part.others)
        }
    }

    /// Stores what the session form holds: as typed, or not at all.
    /// `unanswered` says that an earlier try may have arrived.
    func saveForm(_ session: NewSession, editing: Session?, unanswered: Bool) async throws {
        guard let start = parseDate(session.startTime) else { return }
        let typed = TimeSpan(start: start, seconds: session.actualSeconds, habitId: session.habitId)
        // A change that takes no new time is always allowed; apps drop
        // fractions of a second, hence the second of room.
        var inside = false
        if let editing, let old = parseDate(editing.startTime) {
            inside = typed.start >= old.addingTimeInterval(-1)
                && typed.end <= old.addingTimeInterval(Double(editing.actualSeconds) + 1)
        }
        for attempt in 1... {
            if !inside {
                let others = try await storedSessions(from: typed.start, to: typed.end, except: editing?.id)
                if unanswered && editing == nil && others.contains(where: { isSame($0, typed) }) { break }
                if let other = others.first(where: { overlaps(typed, $0) }) {
                    throw Refusal(errorDescription: overlapMessage(other, editing: editing != nil))
                }
            }
            do {
                if let editing {
                    try await supabase.from("sessions").update(session).eq("id", value: editing.id).execute()
                } else {
                    try await supabase.from("sessions").insert(session).execute()
                }
                break
            } catch let error as PostgrestError where error.hint == "tpom_overlap" && attempt == 1 {
                // Another device saved in between: look again, to name its session.
            }
        }
        await fetchSessions()
        writeWidgetSnapshot()
    }

    /// The sessions that may share time with the span between from and to, by
    /// start. An older session may be 16 hours long.
    private func storedSessions(from: Date, to: Date, except id: Int? = nil) async throws -> [TimeSpan] {
        struct Row: Decodable {
            struct Habit: Decodable { let name: String }
            let id: Int
            let habit_id: Int
            let start_time: String
            let actual_seconds: Int
            let habits: Habit?
        }
        let rows: [Row] = try await supabase.from("sessions")
            .select("id, habit_id, start_time, actual_seconds, habits(name)")
            .gte("start_time", value: iso(from.addingTimeInterval(-16 * 3600)))
            .lt("start_time", value: iso(to))
            .order("start_time")
            .execute()
            .value
        return rows.compactMap { row in
            guard row.id != id, let start = parseDate(row.start_time) else { return nil }
            return TimeSpan(start: start, seconds: row.actual_seconds, habitId: row.habit_id,
                            name: row.habits?.name ?? "Unknown")
        }
    }

    func deleteSession(id: Int) async {
        do {
            try await supabase.from("sessions")
                .delete()
                .eq("id", value: id)
                .execute()
            await fetchSessions()
            writeWidgetSnapshot()
        } catch {
            self.error = friendlyError(error)
        }
    }

    // MARK: - Todos

    func loadTodos(for date: Date) async {
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"
        formatter.timeZone = .current
        let dateStr = formatter.string(from: date)
        do {
            todos = try await supabase.from("todos")
                .select()
                .eq("effective_date", value: dateStr)
                .order("created_at", ascending: true)
                .execute()
                .value
            viewingTodoDate = date
        } catch {
            self.error = friendlyError(error)
        }
    }

    func addTodo(text: String) async {
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"
        formatter.timeZone = .current
        let today = effectiveDay()
        let body = NewTodo(text: text, effectiveDate: formatter.string(from: today))
        do {
            try await supabase.from("todos")
                .insert(body)
                .execute()
            await loadTodos(for: effectiveDay())
        } catch {
            self.error = friendlyError(error)
        }
    }

    func toggleTodo(id: Int, completed: Bool) async {
        struct Patch: Encodable {
            let completed: Bool
            let completed_at: String?
        }
        let isoF = ISO8601DateFormatter()
        isoF.formatOptions = [.withInternetDateTime]
        let patch = Patch(
            completed: completed,
            completed_at: completed ? isoF.string(from: Date()) : nil
        )
        do {
            try await supabase.from("todos")
                .update(patch)
                .eq("id", value: id)
                .execute()
            await loadTodos(for: viewingTodoDate)
        } catch {
            self.error = friendlyError(error)
        }
    }

    func editTodo(id: Int, text: String) async {
        struct Patch: Encodable { let text: String }
        do {
            try await supabase.from("todos")
                .update(Patch(text: text))
                .eq("id", value: id)
                .execute()
            await loadTodos(for: viewingTodoDate)
        } catch {
            self.error = friendlyError(error)
        }
    }

    func deleteTodo(id: Int) async {
        do {
            try await supabase.from("todos")
                .delete()
                .eq("id", value: id)
                .execute()
            await loadTodos(for: viewingTodoDate)
        } catch {
            self.error = friendlyError(error)
        }
    }

    /// Whether the currently-viewed Todo day is today (and thus editable).
    var isTodoViewingToday: Bool {
        let today = effectiveDay()
        return Calendar.current.isDate(viewingTodoDate, inSameDayAs: today)
    }

    // MARK: - Realtime

    func startRealtime() async {
        // Don't start twice
        guard realtimeTask == nil else { return }

        let channel = supabase.realtimeV2.channel("db-changes")
        realtimeChannel = channel

        let sessionChanges = channel.postgresChange(AnyAction.self, table: "sessions")
        let habitChanges = channel.postgresChange(AnyAction.self, table: "habits")
        let todoChanges = channel.postgresChange(AnyAction.self, table: "todos")
        let liveStateChanges = channel.postgresChange(AnyAction.self, table: "live_state")
        let statusChanges = channel.statusChange

        await channel.subscribe()

        realtimeTask = Task {
            await withTaskGroup(of: Void.self) { group in
                group.addTask {
                    for await _ in sessionChanges {
                        await self.fetchSessions()
                        self.writeWidgetSnapshot()
                    }
                }
                group.addTask {
                    for await _ in habitChanges {
                        await self.fetchHabits()
                        self.writeWidgetSnapshot()
                    }
                }
                group.addTask {
                    for await _ in todoChanges {
                        await self.loadTodos(for: self.viewingTodoDate)
                    }
                }
                group.addTask {
                    for await _ in liveStateChanges {
                        await self.fetchLiveState()
                    }
                }
                // Catch-up after a reconnect. postgres_changes are only delivered
                // while subscribed, so anything that changed while the socket was
                // down (sleep, network blip, idle drop) is lost. The channel
                // re-emits `.subscribed` each time it rejoins, so on every
                // *re*-subscribe we re-pull everything to replay what we missed.
                // The very first `.subscribed` (replayed by the status subject on
                // attach) is skipped — fetchAll() already ran before startRealtime.
                group.addTask {
                    var sawInitial = false
                    for await status in statusChanges where status == .subscribed {
                        if !sawInitial {
                            sawInitial = true
                            continue
                        }
                        await self.refreshAllSilently()
                    }
                }
            }
        }
    }

    func stopRealtime() {
        realtimeTask?.cancel()
        realtimeTask = nil
        // Tear down the channel too, otherwise repeated background/foreground
        // cycles accumulate server-side subscriptions.
        if let channel = realtimeChannel {
            realtimeChannel = nil
            Task { await supabase.realtimeV2.removeChannel(channel) }
        }
    }

    // MARK: - Widget

    func writeWidgetSnapshot() {
        let snapshot = WidgetSnapshot(
            dailyHours: dailyHoursForYear(),
            weekByHabit: weekByHabit(),
            todayHours: todayHours(),
            weekHours: weekHours(),
            allTimeHours: allTimeHours(),
            updatedAt: Date()
        )
        WidgetDataStore.save(snapshot)
        WidgetCenter.shared.reloadAllTimelines()
    }

    // MARK: - Computed Stats (4AM day boundary, matching TUI)

    func todayHours() -> Double {
        let todayComp = effectiveDate(Date())
        return sessions.reduce(0.0) { acc, s in
            guard let d = parseDate(s.startTime), effectiveDate(d) == todayComp else { return acc }
            return acc + Double(s.actualSeconds)
        } / 3600.0
    }

    func weekHours() -> Double {
        let calendar = Calendar.current
        let now = Date()
        let shifted = calendar.date(byAdding: .hour, value: -4, to: now)!
        // Find the start of the current ISO week (Monday)
        let weekday = calendar.component(.weekday, from: shifted)
        let daysFromMonday = (weekday == 1) ? 6 : weekday - 2
        let mondayStart = calendar.date(byAdding: .day, value: -daysFromMonday, to: shifted)!
        let monday4am = calendar.startOfDay(for: mondayStart)

        // The actual cutoff is Monday at 4AM
        let mondayCutoff = calendar.date(byAdding: .hour, value: 4, to: monday4am)!

        return sessions.reduce(0.0) { acc, s in
            guard let d = parseDate(s.startTime), d >= mondayCutoff else { return acc }
            return acc + Double(s.actualSeconds)
        } / 3600.0
    }

    func allTimeHours() -> Double {
        sessions.reduce(0.0) { $0 + Double($1.actualSeconds) } / 3600.0
    }

    func dailyHoursForYear() -> [DailyEntry] {
        let calendar = Calendar.current
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"

        // Group sessions by effective date
        var dayMap: [String: Double] = [:]
        for session in sessions {
            guard let date = parseDate(session.startTime) else { continue }
            let comp = effectiveDate(date)
            if let day = calendar.date(from: comp) {
                let key = formatter.string(from: day)
                dayMap[key, default: 0] += Double(session.actualSeconds) / 3600.0
            }
        }

        // Build entries for the last 365 effective days. Use the effective date
        // (4 AM boundary) as the anchor, not raw now, so the "today" cell lines
        // up with the effective-day buckets between midnight and 4 AM.
        let today = calendar.date(from: effectiveDate(Date())) ?? Date()
        var entries: [DailyEntry] = []
        for offset in (0..<365).reversed() {
            if let date = calendar.date(byAdding: .day, value: -offset, to: today) {
                let key = formatter.string(from: date)
                entries.append(DailyEntry(date: key, hours: dayMap[key] ?? 0))
            }
        }
        return entries
    }

    func weekByHabit() -> [HabitWeek] {
        let calendar = Calendar.current
        let now = Date()
        let shifted = calendar.date(byAdding: .hour, value: -4, to: now)!
        let weekday = calendar.component(.weekday, from: shifted)
        let daysFromMonday = (weekday == 1) ? 6 : weekday - 2
        let mondayShifted = calendar.date(byAdding: .day, value: -daysFromMonday, to: shifted)!
        let mondayStart = calendar.startOfDay(for: mondayShifted)
        let mondayCutoff = calendar.date(byAdding: .hour, value: 4, to: mondayStart)!

        // Group sessions by habit, then by weekday
        var habitDays: [Int: [Double]] = [:]
        for session in sessions {
            guard let date = parseDate(session.startTime), date >= mondayCutoff else { continue }

            let shiftedDate = calendar.date(byAdding: .hour, value: -4, to: date)!
            let wd = calendar.component(.weekday, from: shiftedDate)
            let dayIndex = (wd == 1) ? 6 : wd - 2 // 0=Mon, 6=Sun

            if habitDays[session.habitId] == nil {
                habitDays[session.habitId] = Array(repeating: 0.0, count: 7)
            }
            habitDays[session.habitId]![dayIndex] += Double(session.actualSeconds) / 3600.0
        }

        // Include ALL habits, even those with no sessions this week
        return habits.map { habit in
            let daily = habitDays[habit.id] ?? Array(repeating: 0.0, count: 7)
            return HabitWeek(habitName: habit.name, color: habit.color, daily: daily)
        }.sorted { $0.habitName < $1.habitName }
    }

    func todayByHabit() -> [HabitToday] {
        let todayComp = effectiveDate(Date())
        let habitLookup = Dictionary(uniqueKeysWithValues: habits.map { ($0.id, $0) })

        var habitHours: [Int: Double] = [:]
        for session in sessions {
            guard let date = parseDate(session.startTime) else { continue }
            guard effectiveDate(date) == todayComp else { continue }
            habitHours[session.habitId, default: 0] += Double(session.actualSeconds) / 3600.0
        }

        return habitHours.compactMap { habitId, hours in
            guard let habit = habitLookup[habitId] else { return nil }
            return HabitToday(habitName: habit.name, color: habit.color, hours: hours)
        }.sorted { $0.hours > $1.hours }
    }

    /// The streak rule, shared with the terminal (internal/stats/streak.go),
    /// the web and the stats endpoint (stats.ts) and the board SQL:
    /// - A day counts when its time on habits that count for the streak reaches
    ///   `minMinutes` (any time at all when 0). Habits not in the list
    ///   (archived) always count.
    /// - Today counts as soon as it qualifies; until then it neither breaks the
    ///   streak nor uses leeway.
    /// - Walking back from yesterday, a day that does not count uses one leeway
    ///   day of its ISO week: the streak survives but the day adds nothing.
    ///   With no leeway left in that week, the streak ends.
    func calculateStreak(leeway: Int, minMinutes: Int = AppSettings.streakMinMinutes) -> StreakResult {
        let excluded = Set(habits.filter { !$0.countsForStreak }.map { $0.id })
        let calendar = Calendar.current
        let formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd"

        // Seconds per effective day on habits that count
        var dailySeconds: [String: Int] = [:]
        for session in sessions where !excluded.contains(session.habitId) {
            guard let date = parseDate(session.startTime) else { continue }
            if let day = calendar.date(from: effectiveDate(date)) {
                dailySeconds[formatter.string(from: day), default: 0] += session.actualSeconds
            }
        }

        let need = max(1, minMinutes * 60)
        let counts: (Date) -> Bool = { (dailySeconds[formatter.string(from: $0)] ?? 0) >= need }

        let today = calendar.date(from: effectiveDate(Date()))!
        let (todayYear, todayWeek) = calendar.isoWeekAndYear(from: today)
        let currentWeekKey = "\(todayYear)-W\(String(format: "%02d", todayWeek))"
        var leewayUsed: [String: Int] = [:] // weekKey → used count
        var streak = counts(today) ? 1 : 0

        for offset in 1...366 {
            guard let day = calendar.date(byAdding: .day, value: -offset, to: today) else { break }
            if counts(day) {
                streak += 1
                continue
            }
            let (year, week) = calendar.isoWeekAndYear(from: day)
            let weekKey = "\(year)-W\(String(format: "%02d", week))"
            let used = leewayUsed[weekKey] ?? 0
            if used >= leeway { break }
            leewayUsed[weekKey] = used + 1
        }

        let usedThisWeek = leewayUsed[currentWeekKey] ?? 0
        return StreakResult(currentStreak: streak, leewayUsedWeek: usedThisWeek,
                            leewayRemaining: max(0, leeway - usedThisWeek), leewayPerWeek: leeway)
    }

    func sessionsWithHabits() -> [SessionWithHabit] {
        let habitLookup = Dictionary(uniqueKeysWithValues: habits.map { ($0.id, $0) })
        return sessions.map { session in
            SessionWithHabit(session: session, habit: habitLookup[session.habitId])
        }
    }

    // MARK: - Error Handling

    private func friendlyError(_ error: Error) -> String {
        let desc = error.localizedDescription.lowercased()
        if desc.contains("network") || desc.contains("not connected") || desc.contains("timed out") || desc.contains("offline") {
            return "No internet connection. Please check your network."
        }
        if desc.contains("401") || desc.contains("unauthorized") || desc.contains("jwt") || desc.contains("token") {
            return "Session expired. Please sign in again."
        }
        if desc.contains("403") || desc.contains("forbidden") {
            return "Permission denied."
        }
        if desc.contains("duplicate") || desc.contains("unique") {
            return "This item already exists."
        }
        return "Something went wrong. Please try again."
    }

    func clearData() {
        habits = []
        sessions = []
        todos = []
        error = nil
        stopRealtime()
        WidgetDataStore.clear()
    }

    // MARK: - Helpers

    private func effectiveDate(_ date: Date) -> DateComponents {
        let shifted = Calendar.current.date(byAdding: .hour, value: -4, to: date)!
        return Calendar.current.dateComponents([.year, .month, .day], from: shifted)
    }

    /// Returns the effective day for `date` as a Date at midnight local time.
    /// Used by the Todo view to filter rows by `effective_date`.
    func effectiveDay(_ date: Date = Date()) -> Date {
        let comp = effectiveDate(date)
        return Calendar.current.date(from: comp) ?? date
    }

    private func parseDate(_ str: String) -> Date? {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: str) { return d }
        // Try without fractional seconds
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: str)
    }
}

// MARK: - Saving sessions

/// A finished run of the timer on its way to the server.
struct FinishedRun {
    struct Part {
        let whole: TimeSpan       // as it was counted
        var pieces: [TimeSpan]    // what of it is, or is to be, stored
        var others: [TimeSpan] = [] // the sessions that had the rest
    }

    let plannedMinutes: Int
    let completed: Bool
    var parts: [Part]
}

/// Why a typed session was not stored.
struct Refusal: LocalizedError {
    let errorDescription: String?
}

// MARK: - Calendar helpers

private extension Calendar {
    func isoWeekAndYear(from date: Date) -> (Int, Int) {
        let components = self.dateComponents([.yearForWeekOfYear, .weekOfYear], from: date)
        return (components.yearForWeekOfYear ?? 0, components.weekOfYear ?? 0)
    }
}

// MARK: - live_state write payloads

private struct LiveStateStart: Encodable {
    let state = "running"
    let habitId: Int
    let plannedMinutes: Int
    let startedAt: String
    let elapsedBaseSeconds = 0
    let source = "ios"
    let active = true
    let updatedAt: String

    enum CodingKeys: String, CodingKey {
        case state, source, active
        case habitId = "habit_id"
        case plannedMinutes = "planned_minutes"
        case startedAt = "started_at"
        case elapsedBaseSeconds = "elapsed_base_seconds"
        case updatedAt = "updated_at"
    }
}

private struct LiveStatePatch: Encodable {
    let state: String
    let startedAt: String?       // encoded as null when nil (clears the anchor)
    let elapsedBaseSeconds: Int
    let active: Bool
    let updatedAt: String

    enum CodingKeys: String, CodingKey {
        case state, active
        case startedAt = "started_at"
        case elapsedBaseSeconds = "elapsed_base_seconds"
        case updatedAt = "updated_at"
    }

    // Custom encode so startedAt is always sent (as null when nil), not omitted.
    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(state, forKey: .state)
        try c.encode(startedAt, forKey: .startedAt)
        try c.encode(elapsedBaseSeconds, forKey: .elapsedBaseSeconds)
        try c.encode(active, forKey: .active)
        try c.encode(updatedAt, forKey: .updatedAt)
    }
}

private struct LiveStateHeartbeat: Encodable {
    let updatedAt: String
    enum CodingKeys: String, CodingKey { case updatedAt = "updated_at" }
}
