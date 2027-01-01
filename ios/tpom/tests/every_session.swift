import Foundation

// Run with ./run.sh. The widget's own reads, against a server that sends at
// most 1,000 rows a reply.

// In place of WidgetDataStore.swift, which reads this Mac's preferences.
enum WidgetDataStore {
    static func loadToken() -> (accessToken: String, Void)? { ("test", ()) }
}

struct WidgetSnapshot {
    let dailyHours: [DailyEntry], weekByHabit: [HabitWeek]
    let todayHours, weekHours, allTimeHours: Double
    let updatedAt: Date
}

let now = Date()

final class Server: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        let url = request.url!
        var rows: [[String: Any]] = []
        if url.path.hasSuffix("sessions") {
            let query = URLComponents(url: url, resolvingAgainstBaseURL: false)!.queryItems ?? []
            let after = query.first { $0.name == "id" }.flatMap { Int($0.value!.dropFirst(3)) } ?? 0
            var ids = Array(1...2500)
            if query.contains(where: { $0.name == "order" && $0.value == "start_time.desc" }) { ids.reverse() }
            rows = ids.filter { $0 > after }.prefix(1000).map { id in
                ["id": id, "habit_id": 1, "planned_minutes": 30, "actual_seconds": 1800, "overtime_seconds": 0, "completed": true,
                 "start_time": ISO8601DateFormatter().string(from: now.addingTimeInterval(Double(id - 2500) * 7200))]
            }
        }
        client!.urlProtocol(self, didReceive: HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil, headerFields: nil)!,
                            cacheStoragePolicy: .notAllowed)
        client!.urlProtocol(self, didLoad: try! JSONSerialization.data(withJSONObject: rows))
        client!.urlProtocolDidFinishLoading(self)
    }
}

@main
enum EverySessionTest {
    static func main() async {
        URLProtocol.registerClass(Server.self)
        let snapshot = await WidgetAPIClient.fetchSnapshot()
        let days = snapshot?.dailyHours.filter { $0.hours > 0 }.count ?? 0
        let ok = snapshot?.allTimeHours == 1250 && days >= 208
        print("\(ok ? "ok" : "FAIL"): widget counts \(snapshot?.allTimeHours ?? -1) of 1250 hours, on \(days) days")
        exit(ok ? 0 : 1)
    }
}
