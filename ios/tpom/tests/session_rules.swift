import Foundation

// Run with ./run.sh. B46 is the terminal's table, B48 its long pauses.

var failures = 0

func check<T: Equatable>(_ name: String, _ got: T, _ want: T) {
    if got != want {
        failures += 1
        if failures <= 20 { print("FAIL \(name): got \(got), want \(want)") }
    }
}

/// A time on one made-up day in the past, given in seconds or as "15:04:05".
let midnight = ISO8601DateFormatter().date(from: "2025-03-04T00:00:00Z")!

func at(_ seconds: Double) -> Date {
    midnight.addingTimeInterval(seconds)
}

func at(_ clock: String) -> Date {
    at(clock.split(separator: ":").reduce(0) { $0 * 60 + Double($1)! })
}

func span(_ from: String, _ to: String, _ name: String = "") -> TimeSpan {
    TimeSpan(start: at(from), seconds: Int(at(to).timeIntervalSince(at(from))), name: name)
}

func b46() {
    let a = span("10:00:00", "11:00:00", "Maths")
    func part(_ from: String, _ to: String) -> TimeSpan { span(from, to, "Maths") }
    let cases: [(String, [TimeSpan], [TimeSpan], [TimeSpan])] = [
        ("back to back", [span("11:00:00", "12:00:00"), span("09:00:00", "10:00:00")], [a], []),
        ("60 s shared", [span("09:30:00", "10:01:00")], [a], []),
        ("61 s shared", [span("09:30:00", "10:01:01")],
         [part("10:01:01", "11:00:00")], [span("09:30:00", "10:01:01")]),
        ("inside", [span("10:20:00", "10:40:00")],
         [part("10:00:00", "10:20:00"), part("10:40:00", "11:00:00")], [span("10:20:00", "10:40:00")]),
        ("covered by two", [span("10:00:00", "11:00:00"), span("09:00:00", "12:00:00")],
         [], [span("09:00:00", "12:00:00"), span("10:00:00", "11:00:00")]),
        ("40 s inside", [span("10:30:00", "10:30:40")],
         [part("10:00:00", "10:30:00"), part("10:30:40", "11:00:00")], [span("10:30:00", "10:30:40")]),
        ("a small share goes too", [span("09:30:00", "10:00:40"), span("10:50:00", "11:30:00")],
         [part("10:00:40", "10:50:00")], [span("10:50:00", "11:30:00")]),
        ("5 s left", [span("09:00:00", "10:59:55")], [], [span("09:00:00", "10:59:55")]),
        ("10 s left", [span("09:00:00", "10:59:50")],
         [part("10:59:50", "11:00:00")], [span("09:00:00", "10:59:50")]),
    ]
    for (name, others, pieces, clashes) in cases {
        let got = cut(a, others)
        check("B46 \(name): pieces", got.pieces, pieces)
        check("B46 \(name): clashes", got.clashes, clashes)
        for other in others {
            check("B46 \(name): overlaps", overlaps(a, other), clashes.contains(other))
            check("B46 \(name): overlaps, turned", overlaps(other, a), clashes.contains(other))
        }
    }

    let fraction = TimeSpan(start: at("10:00:00").addingTimeInterval(0.3), seconds: 3600)
    let taken = TimeSpan(start: at("10:20:00").addingTimeInterval(0.7), seconds: 600)
    check("B46 whole seconds", cut(fraction, [taken]).pieces,
          [span("10:00:01", "10:20:00"), span("10:30:01", "11:00:00")])

    var over = a
    over.overtime = 1200
    check("B46 overtime", cut(over, [span("10:20:00", "10:40:00")]).pieces.map(\.overtime), [0, 1200])
}

/// The timer as TimerView drives it: a new stretch at the start and at every
/// resume, one count a second.
struct Clock {
    var now = 36_000.0 // 10:00
    var stretches: [Stretch] = []

    mutating func run(_ seconds: Int, resume: Bool = true) {
        if resume { stretches.append(Stretch(at: at(now))) }
        for _ in 0..<seconds {
            now += 1
            stretches.count(at: at(now), overtime: false)
        }
    }

    mutating func pause(_ seconds: Double) { now += seconds }

    var sessions: [TimeSpan] { splitAtPauses(stretches, habitId: 1, name: "Maths") }
}

func b48() {
    func result(_ clock: Clock) -> [String] {
        clock.sessions.map { "\($0.start.timeIntervalSince(at(36_000)))+\($0.seconds)" }
    }
    var c = Clock()
    c.run(1800); c.pause(299); c.run(1800)
    check("B48 pause 4:59", result(c), ["0.0+3600"])
    c = Clock()
    c.run(1800); c.pause(300); c.run(1800)
    check("B48 pause 5:00", result(c), ["0.0+1800", "2100.0+1800"])
    c = Clock() // asleep: no pause, no resume, the ticks just stop for a while
    c.run(1800); c.pause(3600); c.run(1800, resume: false)
    check("B48 asleep", result(c), ["0.0+1800", "5400.0+1800"])
    c = Clock()
    c.run(1800); c.pause(250); c.run(1800, resume: false)
    check("B48 a short sleep", result(c), ["0.0+3600"])
    c = Clock()
    c.run(5); c.pause(3600); c.run(1800)
    check("B48 5 s before an hour", result(c), ["3605.0+1805"])
    c = Clock()
    c.run(1800); c.pause(3600); c.run(5)
    check("B48 5 s after an hour", result(c), ["0.0+1805"])
    c = Clock() // resumed and paused at once, between two short pauses
    c.run(1800); c.pause(200); c.run(0); c.pause(200); c.run(1800)
    check("B48 an empty resume", result(c), ["0.0+3600"])
}

func texts() {
    let maths = span("14:05:00", "15:05:00", "Maths")
    let art = span("13:55:00", "14:25:00", "Art")
    check("F24 some saved", cutMessage(maths, saved: 2400, others: [art], now: at("16:00:00")),
          "Maths 14:05-15:05: 40m saved. The other 20m overlap Art 13:55-14:25, which was saved before. To change that, edit the Log.")
    check("F24 none saved", cutMessage(maths, saved: 0, others: [span("13:55:00", "15:10:00", "Art")], now: at("16:00:00")),
          "Maths 14:05-15:05 was not saved: Art 13:55-15:10 was saved before and covers that time. To change that, edit the Log.")
    check("F24 three others, another day",
          cutMessage(maths, saved: 0, others: [art, span("14:30:00", "14:40:00", "PE"), art],
                     now: at("14:00:00").addingTimeInterval(3 * 86_400)),
          "Maths 14:05-15:05 (4 March) was not saved: Art 13:55-14:25, PE 14:30-14:40, and 1 more were saved before and cover that time. To change that, edit the Log.")
    check("F25 today", overlapMessage(maths, editing: false, now: at("16:00:00")),
          "That overlaps Maths 14:05-15:05 today. Nothing was saved.")
    check("F25 yesterday, at night", overlapMessage(maths, editing: true, now: at("03:00:00").addingTimeInterval(2 * 86_400)),
          "That overlaps Maths 14:05-15:05 yesterday. Nothing was changed.")
    check("F25 another day", overlapMessage(maths, editing: false, now: at("16:00:00").addingTimeInterval(5 * 86_400)),
          "That overlaps Maths 14:05-15:05 on 4 March. Nothing was saved.")
}

/// Small generator with a seed, so that a failure can be run again.
struct Seeded: RandomNumberGenerator {
    var state: UInt64
    mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }
}

/// The seconds of the day a span of whole seconds covers.
func secondsOf(_ s: TimeSpan) -> Set<Int> {
    let from = Int(s.start.timeIntervalSince(at(0)))
    return Set(from..<(from + s.seconds))
}

func generatedCuts(_ random: inout Seeded) {
    for n in 0..<20_000 {
        func any() -> TimeSpan {
            TimeSpan(start: at(Double(Int.random(in: 0..<600, using: &random))),
                     seconds: Int.random(in: 1...300, using: &random))
        }
        var a = any()
        a.overtime = Int.random(in: 0...a.seconds, using: &random)
        let others = (0..<Int.random(in: 0...4, using: &random)).map { _ in any() }
        let (pieces, clashes) = cut(a, others)
        if clashes.isEmpty {
            if pieces != [a] { check("generated cut \(n): unchanged", pieces, [a]) }
            continue
        }
        let taken = others.reduce(into: Set<Int>()) { $0.formUnion(secondsOf($1)) }
        // What is free of a, in unbroken rests of 10 seconds or more.
        var free: [Int] = []
        var rest: [Int] = []
        for second in secondsOf(a).sorted() + [Int.max] {
            if second != Int.max, !taken.contains(second), rest.last.map({ $0 + 1 == second }) ?? true {
                rest.append(second)
                continue
            }
            if rest.count >= 10 { free += rest }
            rest = second != Int.max && !taken.contains(second) ? [second] : []
        }
        let got = pieces.flatMap { secondsOf($0).sorted() }
        if got != free { check("generated cut \(n): pieces are the free time", got, free) }
        let overtime = secondsOf(a).sorted().suffix(a.overtime)
        for piece in pieces where piece.overtime != secondsOf(piece).intersection(overtime).count {
            check("generated cut \(n): overtime", piece.overtime, secondsOf(piece).intersection(overtime).count)
        }
    }
}

func generatedRuns(_ random: inout Seeded) {
    for n in 0..<3_000 {
        var clock = Clock()
        var counted = 0
        for part in 0..<Int.random(in: 1...6, using: &random) {
            let seconds = Bool.random(using: &random)
                ? Int.random(in: 0...12, using: &random) : Int.random(in: 0...900, using: &random)
            let asleep = part > 0 && Bool.random(using: &random)
            if part > 0 { clock.pause(Double(Int.random(in: 0...900, using: &random))) }
            clock.run(seconds, resume: !asleep)
            counted += seconds
        }
        let sessions = clock.sessions
        check("generated run \(n): lengths add up", sessions.reduce(0) { $0 + $1.seconds }, counted)
        if sessions.count > 1 {
            check("generated run \(n): none under 10 s", sessions.allSatisfy { $0.seconds >= 10 }, true)
        }
        for (a, b) in zip(sessions, sessions.dropFirst()) {
            check("generated run \(n): no overlap", overlaps(a, b), false)
        }
    }
}

/// Saving as DataService does it, against a list in place of the server: tries
/// fail before or after the request arrives, and others save in between. The
/// run must be stored once, and nothing may be stored twice.
func generatedSaves(_ random: inout Seeded) {
    for n in 0..<5_000 {
        var stored: [TimeSpan] = []
        func someoneElse() {
            let other = TimeSpan(start: at(Double(Int.random(in: 0..<900, using: &random))),
                                 seconds: Int.random(in: 1...300, using: &random), habitId: 2)
            if !stored.contains(where: { overlaps($0, other) }) { stored.append(other) }
        }
        let whole = TimeSpan(start: at(Double(Int.random(in: 100..<500, using: &random))),
                             seconds: Int.random(in: 1...400, using: &random), habitId: 1)
        var pieces = [whole]
        var others: [TimeSpan] = []
        var done = false
        var mine: [TimeSpan] = []
        for attempt in 0..<12 where !done {
            if Bool.random(using: &random) { someoneElse() }
            if attempt < 11 && Int.random(in: 0..<4, using: &random) == 0 { continue } // no answer to the look
            let fitted = fit(pieces, into: stored)
            pieces = fitted.pieces
            others += fitted.clashes
            let fate = attempt < 11 ? Int.random(in: 0..<4, using: &random) : 3
            if fate == 0 { continue } // the request is lost
            stored += fitted.new
            mine += fitted.new
            done = fate != 1 // 1: stored, but the reply is lost
        }
        check("generated save \(n): ends", done, true)
        check("generated save \(n): what is kept is what is stored", mine.map(\.seconds).reduce(0, +),
              pieces.map(\.seconds).reduce(0, +))
        for (i, a) in mine.enumerated() {
            for b in stored where b != a && overlaps(a, b) {
                check("generated save \(n): no overlap", "\(a)", "\(b)")
            }
            check("generated save \(n): stored once", mine.enumerated().contains { $0 != i && isSame($1, a) }, false)
        }
        if mine.map(\.seconds).reduce(0, +) < whole.seconds {
            check("generated save \(n): a cut is told", others.isEmpty, false)
        }
    }
}

@main
enum SessionRulesTests {
    static func main() {
        let seed = UInt64(ProcessInfo.processInfo.environment["SEED"] ?? "") ?? 1
        var random = Seeded(state: seed)
        b46()
        b48()
        texts()
        generatedCuts(&random)
        generatedRuns(&random)
        generatedSaves(&random)
        print(failures == 0 ? "ok: B46, B48, texts, 28,000 generated cases, seed \(seed)" : "\(failures) failures, seed \(seed)")
        exit(failures == 0 ? 0 : 1)
    }
}
