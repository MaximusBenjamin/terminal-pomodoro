import SwiftUI
import Supabase
import UIKit

/// Gates device orientation. The app is portrait by default. While a timer is
/// active *and* the phone is physically held sideways, ContentView flips this to
/// landscape-only, which forces the interface to rotate into the immersive
/// FocusClockView even when the user has Portrait Orientation Lock enabled — a
/// landscape-only app overrides the rotation lock, the way video players do.
final class AppDelegate: NSObject, UIApplicationDelegate {
    static var orientationMask: UIInterfaceOrientationMask = .portrait

    func application(_ application: UIApplication,
                     supportedInterfaceOrientationsFor window: UIWindow?) -> UIInterfaceOrientationMask {
        AppDelegate.orientationMask
    }
}

@main
struct tpomApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var isAuthenticated = false
    @State private var isLoading = true

    var body: some Scene {
        WindowGroup {
            Group {
                if isLoading {
                    // Blank dark screen while checking session — avoids flashing login screen
                    Theme.bg.ignoresSafeArea()
                } else if isAuthenticated {
                    ContentView()
                } else {
                    AuthView(isAuthenticated: $isAuthenticated)
                }
            }
            .preferredColorScheme(.dark)
            .task {
                // Single loop handles all auth events including initial session check
                for await (_, session) in supabase.auth.authStateChanges {
                    isAuthenticated = session != nil
                    isLoading = false
                    if let session = session {
                        WidgetDataStore.saveToken(WidgetAuthToken(
                            accessToken: session.accessToken
                        ))
                    }
                }
            }
        }
    }
}
