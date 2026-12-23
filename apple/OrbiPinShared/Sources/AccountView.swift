import AuthenticationServices
import OrbiPinCore
import SwiftUI

/// Request an unused server challenge only after the user acts, including when
/// confirming deletion. No name or email scope is needed to sync a workspace.
extension AuthorizationController {
    func appleAuthorization() async throws -> (proof: AppleProof, user: String) {
        let client = OrbiPinClient(baseURL: OrbiPinClient.serviceURL)
        let nonce = try await client.appleChallenge()
        try Task.checkCancellation()
        let request = ASAuthorizationAppleIDProvider().createRequest()
        request.nonce = nonce
        guard case .appleID(let credential) = try await performRequest(request),
              !credential.user.isEmpty else { throw OrbiPinError.invalidResponse }
        let proof = try AppleProof(identityToken: credential.identityToken,
                                   authorizationCode: credential.authorizationCode, nonce: nonce)
        return (proof, credential.user)
    }
}

struct AccountView: View {
    @ObservedObject var session: DeviceSession
    @ObservedObject var links: LinkRouter
    let start: () async -> Void
    let disconnect: () async -> Void

    @AppStorage("account.appleUser") private var appleUser = ""
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.authorizationController) private var authorizationController
    @Environment(\.colorScheme) private var colorScheme
    @State private var exploring = false
    @State private var addAfterSignIn: StarterCard?
    @State private var installError: String?
    @State private var signingIn = false
    @State private var failure: String?

    var body: some View {
        Group {
            if session.isSignedIn {
                ProgramLibrary(session: session, disconnect: disconnect, pendingSurfaceID: $links.pendingSurfaceID)
                    .environmentObject(links)
            } else {
                NavigationStack {
                    welcome
                        .toolbar {
                            ToolbarItemGroup(placement: .primaryAction) {
                                #if canImport(AlarmKit)
                                if #available(iOS 26, *), !ProcessInfo.processInfo.isiOSAppOnMac {
                                    NavigationLink { ClockLibrary() } label: {
                                        Label(String(localized: "title", table: "Clocks"), systemImage: "alarm")
                                    }
                                    .accessibilityIdentifier("welcome.clock")
                                }
                                #endif
                            }
                        }
                }
                .tint(AppStyle.brand)
            }
        }
        .managementError($installError)
        .overlay(alignment: .bottom) {
            if links.failed {
                Label(links.failureMessage, systemImage: "exclamationmark.circle")
                    .font(.callout.weight(.medium))
                    .padding(.horizontal, 18).padding(.vertical, 12)
                    .background(.regularMaterial, in: Capsule())
                    .padding(.bottom).allowsHitTesting(false)
            }
        }
        .onOpenURL { links.receive($0, active: scenePhase == .active) }
        .task(id: scenePhase) {
            guard scenePhase == .active else { links.deactivate(); return }
            links.activate()
            guard session.isSignedIn else { return }
            await checkAuthorization()
            guard !Task.isCancelled, session.isSignedIn else { return }
            await start()
        }
        .onReceive(NotificationCenter.default.publisher(for: ASAuthorizationAppleIDProvider.credentialRevokedNotification)) { _ in
            Task { await checkAuthorization() }
        }
        .onChange(of: session.isSignedIn) { _, signedIn in
            if !signedIn {
                appleUser = ""
                addAfterSignIn = nil
                links.pendingSurfaceID = nil
            }
        }
    }

    private var welcome: some View {
        GeometryReader { bounds in
            ScrollView {
                VStack(spacing: 0) {
                    Spacer(minLength: 24)
                    Image("OrbiPinLogo")
                        .resizable()
                        .frame(width: 100, height: 100)
                        .clipShape(RoundedRectangle(cornerRadius: 23, style: .continuous))
                        .accessibilityHidden(true)
                    Text(verbatim: "OrbiPin")
                        .font(.system(.largeTitle, design: .rounded, weight: .bold))
                        .padding(.top, 22)
                        .accessibilityAddTraits(.isHeader)
                    Text("account.intro")
                        .font(.body)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.top, 10)
                    Spacer(minLength: 44)
                    Text("account.storage")
                        .font(.footnote)
                        .multilineTextAlignment(.center)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(.bottom, 12)
                    if signingIn {
                        ProgressView("account.signingIn").frame(height: 52)
                    } else {
                        AppleButton(style: colorScheme == .dark ? .white : .black) {
                            Task { await signIn() }
                        }
                        .id(colorScheme)
                        .frame(height: 52)
                    }
                    Button { exploring = true } label: {
                        Text("browse", tableName: "Starters")
                            .font(.headline)
                            .frame(minHeight: 44)
                    }
                    .accessibilityIdentifier("welcome.examples")
                    .buttonStyle(.plain)
                    .foregroundStyle(AppStyle.brand)
                    .padding(.top, 8)
                    .disabled(signingIn)
                    HStack(spacing: 22) {
                        Link("links.privacy", destination: OrbiPinClient.serviceURL.appending(path: "privacy"))
                            .frame(minHeight: 44)
                        Link("links.supportShort", destination: OrbiPinClient.serviceURL.appending(path: "support"))
                            .frame(minHeight: 44)
                    }
                    .font(.footnote)
                    .padding(.top, 6)
                }
                .frame(maxWidth: 340)
                .frame(maxWidth: .infinity, minHeight: max(0, bounds.size.height - 68))
                .padding(.horizontal, 28)
                .padding(.vertical, 34)
            }
        }
        .sheet(isPresented: $exploring, onDismiss: {
            guard let selected = addAfterSignIn else { return }
            addAfterSignIn = nil
            Task { await signIn(adding: selected) }
        }) {
            StarterGallery(session: nil, onSignIn: { selected in
                addAfterSignIn = selected
                exploring = false
            })
        }
        .alert("account.signInFailed", isPresented: Binding(
            get: { failure != nil }, set: { if !$0 { failure = nil } }
        )) {
            Button("common.ok", role: .cancel) {}
        } message: { Text(failure ?? "") }
    }

    @MainActor
    private func signIn(adding starter: StarterCard? = nil) async {
        guard !signingIn, !session.isSignedIn else { return }
        signingIn = true
        defer { signingIn = false }
        do {
            let result = try await authorizationController.appleAuthorization()
            try await session.signIn(with: result.proof, device: .current)
            appleUser = result.user
            let device = session.store.deviceId
            await start()
            if let starter, session.store.deviceId == device, session.isSignedIn {
                do { links.pendingSurfaceID = try await starter.install(in: session) }
                catch is CancellationError { return }
                catch { installError = ManagementMessage.text(error) }
            }
        } catch ASAuthorizationError.canceled {
            return
        } catch is CancellationError {
            return
        } catch {
            failure = AppMessage.forError(error)
        }
    }

    @MainActor
    private func checkAuthorization() async {
        let user = appleUser
        guard let device = session.store.deviceId, !user.isEmpty, session.isSignedIn else { return }
        let status = try? await ASAuthorizationAppleIDProvider().credentialState(forUserID: user)
        // An offline lookup does not revoke a valid session.
        guard status == .revoked || status == .notFound,
              session.store.deviceId == device, appleUser == user else { return }
        let client = session.makeClient(timeout: 5)
        await disconnect()
        try? await client?.signOut()
    }

}

private extension DeviceRegistration {
    @MainActor static var current: Self {
        if ProcessInfo.processInfo.isiOSAppOnMac {
            return Self(name: "Mac", platform: "macos", model: "Mac", osVersion: UIDevice.current.systemVersion,
                        capabilities: DeviceCapabilities(widgets: false, liveActivities: false, dynamicIsland: false,
                                                         lockScreen: false, menuBar: false))
        }
        let device = UIDevice.current
        let phone = device.userInterfaceIdiom == .phone
        return Self(name: device.model, platform: phone ? "ios" : "ipados", model: device.model,
                    osVersion: device.systemVersion, capabilities: DeviceCapabilities(
                        widgets: true, liveActivities: true, dynamicIsland: phone, lockScreen: true, menuBar: false
                    ))
    }
}

/// SwiftUI's SignInWithAppleButton has a synchronous onRequest. Use the same
/// native control so we can await the challenge before starting authorization.
private struct AppleButton {
    let style: ASAuthorizationAppleIDButton.Style
    let action: () -> Void

    final class Coordinator: NSObject {
        let action: () -> Void
        init(_ action: @escaping () -> Void) { self.action = action }
        @objc func activate() { action() }
    }

    func makeCoordinator() -> Coordinator { Coordinator(action) }
}

extension AppleButton: UIViewRepresentable {
    func makeUIView(context: Context) -> ASAuthorizationAppleIDButton {
        let button = ASAuthorizationAppleIDButton(type: .signIn, style: style)
        button.cornerRadius = 15
        button.addTarget(context.coordinator, action: #selector(Coordinator.activate), for: .touchUpInside)
        return button
    }
    func updateUIView(_ view: ASAuthorizationAppleIDButton, context: Context) {}
}
