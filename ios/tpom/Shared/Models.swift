import Foundation

struct Habit: Codable, Identifiable {
    let id: Int
    let userId: UUID?
    let name: String
    let color: String
    let archived: Bool
    let countsForStreak: Bool
    let createdAt: String?

    enum CodingKeys: String, CodingKey {
        case id
        case userId = "user_id"
        case name, color, archived
        case countsForStreak = "counts_for_streak"
        case createdAt = "created_at"
    }
}

struct Session: Codable, Identifiable {
    let id: Int
    let userId: UUID?
    let habitId: Int
    let plannedMinutes: Int
    let actualSeconds: Int
    let overtimeSeconds: Int
    let completed: Bool
    let startTime: String
    let createdAt: String?

    enum CodingKeys: String, CodingKey {
        case id
        case userId = "user_id"
        case habitId = "habit_id"
        case plannedMinutes = "planned_minutes"
        case actualSeconds = "actual_seconds"
        case overtimeSeconds = "overtime_seconds"
        case completed
        case startTime = "start_time"
        case createdAt = "created_at"
    }
}

/// Every session, newest first. The server cuts a reply at 1,000 rows, so `read`
/// gives the first 1,000 by id after the given one.
func everySession(_ read: (_ after: Int) async throws -> [Session]) async rethrows -> [Session] {
    var all: [Session] = []
    while true {
        let page = try await read(all.last?.id ?? 0)
        all += page
        if page.count < 1000 { return all.sorted { $0.startTime > $1.startTime } }
    }
}

// For inserts (no id, no user_id -- Supabase sets these via defaults and RLS)
struct NewHabit: Codable {
    let name: String
    let color: String
}

struct NewSession: Codable {
    let habitId: Int
    let plannedMinutes: Int
    let actualSeconds: Int
    let overtimeSeconds: Int
    let completed: Bool
    let startTime: String

    enum CodingKeys: String, CodingKey {
        case habitId = "habit_id"
        case plannedMinutes = "planned_minutes"
        case actualSeconds = "actual_seconds"
        case overtimeSeconds = "overtime_seconds"
        case completed
        case startTime = "start_time"
    }
}

// MARK: - Live timer state (cross-device sync)

/// The currently-running timer for the user (single row, anchor model).
/// Consumers derive the live clock from startedAt + elapsedBaseSeconds + wall
/// time, so the row is only written on state transitions (no per-second writes).
struct LiveState: Codable, Equatable {
    let userId: UUID?
    let state: String            // idle | running | paused | overtime
    let habitId: Int?
    let plannedMinutes: Int
    let startedAt: String?       // ISO8601; anchor of current segment, nil when idle/paused
    let elapsedBaseSeconds: Int
    let source: String           // terminal | ios
    let active: Bool
    let updatedAt: String?

    enum CodingKeys: String, CodingKey {
        case userId = "user_id"
        case state
        case habitId = "habit_id"
        case plannedMinutes = "planned_minutes"
        case startedAt = "started_at"
        case elapsedBaseSeconds = "elapsed_base_seconds"
        case source
        case active
        case updatedAt = "updated_at"
    }
}

// MARK: - Todo

struct Todo: Codable, Identifiable, Equatable {
    let id: Int
    let userId: UUID?
    let text: String
    let completed: Bool
    let effectiveDate: String   // YYYY-MM-DD
    let createdAt: String?
    let completedAt: String?

    enum CodingKeys: String, CodingKey {
        case id
        case userId = "user_id"
        case text, completed
        case effectiveDate = "effective_date"
        case createdAt = "created_at"
        case completedAt = "completed_at"
    }
}

struct NewTodo: Codable {
    let text: String
    let effectiveDate: String  // YYYY-MM-DD

    enum CodingKeys: String, CodingKey {
        case text
        case effectiveDate = "effective_date"
    }
}

// For session list display (joined with habit)
struct SessionWithHabit: Identifiable {
    let session: Session
    let habit: Habit?
    var id: Int { session.id }
}

// Stats display models used by HeatmapView, WeeklyChartView, StatsView
struct DailyEntry: Identifiable, Codable {
    let date: String
    let hours: Double
    var id: String { date }

    enum CodingKeys: String, CodingKey {
        case date, hours
    }
}

struct HabitWeek: Identifiable, Codable {
    let habitName: String
    let color: String
    let daily: [Double] // 7 elements, Mon-Sun
    var id: String { habitName }

    enum CodingKeys: String, CodingKey {
        case habitName, color, daily
    }
}

struct HabitToday: Identifiable {
    let habitName: String
    let color: String
    let hours: Double
    var id: String { habitName }
}

struct StreakResult {
    let currentStreak: Int
    let leewayUsedWeek: Int
    let leewayRemaining: Int
    let leewayPerWeek: Int
}

// Persists user settings in shared UserDefaults
enum AppSettings {
    private static let suiteName = "group.com.maximus.tpom"
    private static let leewayKey = "leeway_days_per_week"

    static var leewayDaysPerWeek: Int {
        get { UserDefaults(suiteName: suiteName)?.integer(forKey: leewayKey) ?? 0 }
        set { UserDefaults(suiteName: suiteName)?.set(newValue, forKey: leewayKey) }
    }

    private static let streakMinKey = "streak_min_minutes"

    /// Minutes a day needs (on habits that count for the streak) to count;
    /// 0 means any session. Read from user_settings.streak_min_minutes.
    static var streakMinMinutes: Int {
        get { UserDefaults(suiteName: suiteName)?.integer(forKey: streakMinKey) ?? 0 }
        set { UserDefaults(suiteName: suiteName)?.set(newValue, forKey: streakMinKey) }
    }
}

// MARK: - Rules for sessions

// A session occupies the time from its start to its start plus its length.
// The same definitions as the terminal's, so both cut alike.

/// The longest a session, and a whole run of the timer, may last.
let maxSessionSeconds = 2 * 60 * 60
/// A pause this long begins a new session.
let longPause: TimeInterval = 5 * 60
/// Less than this is not kept as a session of its own.
private let shortestPiece = 10

/// The time one session occupies. Overtime is its last part.
struct TimeSpan: Equatable {
    var start: Date
    var seconds: Int
    var overtime = 0
    var habitId = 0
    var name = ""
    var end: Date { start.addingTimeInterval(Double(seconds)) }
}

/// The time a and b have in common; zero or less when they have none.
private func shared(_ a: TimeSpan, _ b: TimeSpan) -> TimeInterval {
    min(a.end, b.end).timeIntervalSince(max(a.start, b.start))
}

private func wholeSecond(_ date: Date, _ rule: FloatingPointRoundingRule = .down) -> Date {
    Date(timeIntervalSinceReferenceDate: date.timeIntervalSinceReferenceDate.rounded(rule))
}

/// Two sessions overlap when they share more than 60 seconds, or more than half
/// of the shorter one if that is less.
func overlaps(_ a: TimeSpan, _ b: TimeSpan) -> Bool {
    shared(a, b) > min(60, Double(a.seconds) / 2, Double(b.seconds) / 2)
}

/// Takes from s the time that others already occupy. When none of them overlaps
/// s, pieces is s itself. Otherwise all time shared with any of them goes, and
/// what is left comes in whole seconds, without pieces under 10 seconds.
/// clashes are those that overlap s, by start.
func cut(_ s: TimeSpan, _ others: [TimeSpan]) -> (pieces: [TimeSpan], clashes: [TimeSpan]) {
    let others = others.sorted { $0.start < $1.start }
    let clashes = others.filter { overlaps(s, $0) }
    if clashes.isEmpty { return ([s], []) }

    let over = TimeSpan(start: s.end.addingTimeInterval(-Double(s.overtime)), seconds: s.overtime)
    var pieces: [TimeSpan] = []
    var from = s.start
    func keep(to: Date) {
        let start = wholeSecond(from, .up)
        let seconds = Int(wholeSecond(to).timeIntervalSince(start))
        guard seconds >= shortestPiece else { return }
        var piece = s
        piece.start = start
        piece.seconds = seconds
        piece.overtime = max(Int(shared(piece, over)), 0)
        pieces.append(piece)
    }
    for other in others where shared(s, other) > 0 {
        keep(to: other.start)
        from = max(from, other.end)
    }
    keep(to: s.end)
    return (pieces, clashes)
}

/// Part of a run of the timer, as it was counted.
struct Stretch: Equatable {
    var start: Date
    var end: Date // the last counted second
    var seconds = 0
    var overtime = 0

    init(at now: Date) {
        start = wholeSecond(now)
        end = now
    }
}

extension [Stretch] {
    /// Counts one second that ends now. Ticks a long pause apart mean that the
    /// phone slept, so a new stretch begins.
    mutating func count(at now: Date, overtime: Bool) {
        if last.map({ now.timeIntervalSince($0.end) >= longPause }) ?? true {
            append(Stretch(at: now.addingTimeInterval(-1)))
        }
        self[endIndex - 1].end = now
        self[endIndex - 1].seconds += 1
        if overtime { self[endIndex - 1].overtime += 1 }
    }
}

/// The sessions a run is saved as: a pause of 5 minutes or longer begins a new
/// one. Under 10 seconds it joins the next one (the last: the one before), and
/// the result starts where the longer of the two did. The lengths always add up
/// to the time counted.
func splitAtPauses(_ stretches: [Stretch], habitId: Int, name: String) -> [TimeSpan] {
    func join(_ a: Stretch, _ b: Stretch) -> Stretch {
        var joined = b
        joined.start = a.seconds >= b.seconds ? a.start : b.start
        joined.seconds = a.seconds + b.seconds
        joined.overtime = a.overtime + b.overtime
        return joined
    }
    var runs: [Stretch] = []
    for stretch in stretches {
        if let last = runs.last, stretch.start.timeIntervalSince(last.end) < longPause {
            var joined = join(last, stretch)
            joined.start = last.start
            runs[runs.count - 1] = joined
        } else {
            runs.append(stretch)
        }
    }
    while runs.count > 1, let i = runs.firstIndex(where: { $0.seconds < shortestPiece }) {
        let first = min(i, runs.count - 2)
        runs[first] = join(runs[first], runs[first + 1])
        runs.remove(at: first + 1)
    }
    return runs.map {
        TimeSpan(start: $0.start, seconds: $0.seconds, overtime: $0.overtime, habitId: habitId, name: name)
    }
}

/// The same session, as far as a second save can tell.
func isSame(_ a: TimeSpan, _ b: TimeSpan) -> Bool {
    a.habitId == b.habitId && a.seconds == b.seconds && wholeSecond(a.start) == wholeSecond(b.start)
}

/// What one attempt to save makes of the pieces of a session, beside what is
/// stored now: a piece stored before (its reply was lost) stays as it is, the
/// rest is cut to the time still free. new is what remains to be sent.
func fit(_ pieces: [TimeSpan], into stored: [TimeSpan]) -> (pieces: [TimeSpan], new: [TimeSpan], clashes: [TimeSpan]) {
    var result: (pieces: [TimeSpan], new: [TimeSpan], clashes: [TimeSpan]) = ([], [], [])
    for piece in pieces {
        if stored.contains(where: { isSame($0, piece) }) {
            result.pieces.append(piece)
        } else {
            let (left, clashes) = cut(piece, stored)
            result.pieces += left
            result.new += left
            result.clashes += clashes
        }
    }
    return result
}

// MARK: - What is said about taken time

private func format(_ date: Date, _ pattern: String) -> String {
    let formatter = DateFormatter()
    formatter.locale = Locale(identifier: "en_US_POSIX")
    formatter.dateFormat = pattern
    return formatter.string(from: date)
}

private func times(_ s: TimeSpan) -> String {
    "\(format(s.start, "HH:mm"))-\(format(s.end, "HH:mm"))"
}

/// The day a time belongs to; a day begins at 4 AM.
private func day(_ date: Date) -> Date {
    let calendar = Calendar.current
    return calendar.startOfDay(for: calendar.date(byAdding: .hour, value: -4, to: date)!)
}

private func length(_ seconds: Int) -> String {
    if seconds < 60 { return "\(seconds)s" }
    if seconds < 3600 { return "\(seconds / 60)m" }
    return "\(seconds / 3600)h \(seconds % 3600 / 60)m"
}

/// For a run of which not everything could be saved.
func cutMessage(_ whole: TimeSpan, saved: Int, others: [TimeSpan], now: Date = Date()) -> String {
    var names = others.prefix(2).map { "\($0.name) \(times($0))" }
    if others.count > 2 { names.append("and \(others.count - 2) more") }
    let list = others.count == 2 ? names.joined(separator: " and ") : names.joined(separator: ", ")
    let many = others.count > 1
    var session = "\(whole.name) \(times(whole))"
    if day(whole.start) != day(now) { session += " (\(format(day(whole.start), "d MMMM")))" }
    if saved == 0 {
        return "\(session) was not saved: \(list) \(many ? "were" : "was") saved before and \(many ? "cover" : "covers") that time. To change that, edit the Log."
    }
    return "\(session): \(length(saved)) saved. The other \(length(whole.seconds - saved)) overlap \(list), which \(many ? "were" : "was") saved before. To change that, edit the Log."
}

/// For a typed session that would take time another one has.
func overlapMessage(_ other: TimeSpan, editing: Bool, now: Date = Date()) -> String {
    let calendar = Calendar.current
    let when: String
    if day(other.start) == day(now) {
        when = "today"
    } else if day(other.start) == calendar.date(byAdding: .day, value: -1, to: day(now)) {
        when = "yesterday"
    } else {
        when = "on \(format(day(other.start), "d MMMM"))"
    }
    return "That overlaps \(other.name) \(times(other)) \(when). Nothing was \(editing ? "changed" : "saved")."
}
