import Foundation
import Supabase

let supabase = SupabaseClient(
    supabaseURL: URL(string: "https://dqnvsgtksqhbrmqchlds.supabase.co")!,
    supabaseKey: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJzdXBhYmFzZSIsInJlZiI6ImRxbnZzZ3Rrc3FoYnJtcWNobGRzIiwicm9sZSI6ImFub24iLCJpYXQiOjE3NzUxNjQxNDMsImV4cCI6MjA5MDc0MDE0M30.ew7OMJlZQDdpi1d7Mfe6s7kcA6wuNtAIZxFGNdVBxjw",
    options: SupabaseClientOptions(
        auth: SupabaseClientOptions.AuthOptions(
            emitLocalSessionAsInitialSession: true
        ),
        // The database checks the rules for sessions for apps that say they know them.
        global: .init(headers: ["X-Tpom-Rules": "1"]),
        realtime: RealtimeClientOptions(
            // Default is 5 reconnect attempts (~35s); after that realtime gives up
            // permanently while the app stays foreground, silently freezing
            // cross-device sync until the next background→foreground cycle. Keep
            // retrying so a longer network blip self-heals. Backgrounding tears the
            // channel down explicitly (see DataService.stopRealtime), so this only
            // affects the foreground session.
            maxRetryAttempts: 1_000_000
        )
    )
)
