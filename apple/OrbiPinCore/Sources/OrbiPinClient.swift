import Foundation

/// HTTP client for OrbiPin Protocol v1 device endpoints.
public final class OrbiPinClient: @unchecked Sendable {
    public let baseURL: URL
    public let token: String?
    public let timeout: TimeInterval
    private let session: URLSession

    // Reuse connections across actions and sync calls. Authentication stays
    // on each URLRequest, never in cookies, credentials, or a response cache.
    private static let transport: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.timeoutIntervalForResource = 30
        configuration.waitsForConnectivity = false
        configuration.httpShouldSetCookies = false
        configuration.httpCookieStorage = nil
        configuration.urlCredentialStorage = nil
        configuration.urlCache = nil
        return URLSession(configuration: configuration)
    }()

    public init(baseURL: URL, token: String? = nil, timeout: TimeInterval = 15, session: URLSession? = nil) {
        self.baseURL = baseURL
        self.token = token
        self.timeout = timeout
        self.session = session ?? Self.transport
    }

    // MARK: - URL helpers (pure, testable)

    /// Joins a base URL (which may include a path prefix) with an API path.
    public static func endpoint(baseURL: URL, path: String, queryItems: [URLQueryItem] = []) -> URL? {
        guard var components = URLComponents(url: baseURL, resolvingAgainstBaseURL: false) else { return nil }
        var basePath = components.path
        while basePath.hasSuffix("/") {
            basePath.removeLast()
        }
        let suffix = path.hasPrefix("/") ? path : "/" + path
        components.path = basePath + suffix
        if !queryItems.isEmpty {
            components.queryItems = queryItems
        }
        return components.url
    }

    public static func makeRequest(
        baseURL: URL,
        token: String? = nil,
        method: String,
        path: String,
        queryItems: [URLQueryItem] = [],
        body: Data? = nil,
        timeout: TimeInterval? = nil
    ) throws -> URLRequest {
        guard let url = endpoint(baseURL: baseURL, path: path, queryItems: queryItems) else {
            throw OrbiPinError.invalidURL
        }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let token, !token.isEmpty {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            request.httpBody = body
            request.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        }
        if let timeout {
            request.timeoutInterval = timeout
        }
        return request
    }

    /// Builds the `POST /api/v1/actions` request used by intent and app interactions.
    public static func makeActionRequest(
        baseURL: URL,
        token: String,
        surfaceId: String,
        actionId: String,
        payload: String = "",
        requestId: String? = nil
    ) throws -> URLRequest {
        let action = ActionRequest(
            surfaceId: surfaceId,
            actionId: actionId,
            params: ActionPayload.decode(payload),
            requestId: requestId
        )
        return try makeActionRequest(baseURL: baseURL, token: token, action: action)
    }

    private static func makeActionRequest(baseURL: URL, token: String, action: ActionRequest) throws -> URLRequest {
        let body = try JSONEncoder().encode(action)
        return try makeRequest(baseURL: baseURL, token: token, method: "POST", path: "/api/v1/actions", body: body)
    }

    // MARK: - Device endpoints

    public func signOut() async throws {
        try await sendNoContent(authorizedRequest(method: "DELETE", path: "/api/v1/device/self"))
    }

    public func deviceState() async throws -> ActiveSurface {
        let request = try authorizedRequest(method: "GET", path: "/api/v1/device/state")
        return try await send(request, as: ActiveSurface.self, expecting: [200])
    }

    /// Native clients can authenticate the upgrade without putting the token in a URL.
    public func socketRequest() throws -> URLRequest {
        var request = try authorizedRequest(method: "GET", path: "/api/v1/ws")
        guard let url = request.url, var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            throw OrbiPinError.invalidURL
        }
        components.scheme = components.scheme == "http" ? "ws" : "wss"
        guard let socketURL = components.url else { throw OrbiPinError.invalidURL }
        request.url = socketURL
        return request
    }

    public func changeCard(_ id: String, change: CardChange) async throws {
        let request = try authorizedRequest(method: "PATCH", path: cardPath(id), body: JSONEncoder().encode(change))
        try await sendNoContent(request)
    }

    public func removeCard(_ id: String) async throws {
        guard let token, !token.isEmpty else { throw OrbiPinError.missingCredentials }
        let request = try Self.makeRequest(
            baseURL: baseURL, token: token, method: "DELETE", path: cardPath(id),
            queryItems: [URLQueryItem(name:"scope", value:"widget")], timeout:timeout
        )
        try await sendNoContent(request)
    }

    private func cardPath(_ id: String) throws -> String {
        guard !id.isEmpty, !id.contains("/"), id != ".", id != ".." else { throw OrbiPinError.invalidURL }
        return "/api/v1/cards/" + id
    }

    public func registerPushToken(kind: PushTokenKind, token: String) async throws {
        let body = try JSONEncoder().encode(PushTokenRequest(kind: kind, token: token))
        let request = try authorizedRequest(method: "POST", path: "/api/v1/device/push-tokens", body: body)
        try await sendNoContent(request)
    }

    public func registerLiveActivity(
        surfaceId: String, activityId: String, pushToken: String, origin: ActivityOrigin? = nil
    ) async throws {
        let body = try JSONEncoder().encode(
            LiveActivityRegistration(surfaceId: surfaceId, activityId: activityId, pushToken: pushToken, origin: origin)
        )
        let request = try authorizedRequest(method: "POST", path: "/api/v1/device/live-activities", body: body)
        try await sendNoContent(request)
    }

    public func deleteLiveActivity(activityId: String) async throws {
        let encoded = activityId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? activityId
        let request = try authorizedRequest(method: "DELETE", path: "/api/v1/device/live-activities/\(encoded)")
        try await sendNoContent(request)
    }

    public func submitAction(_ action: ActionRequest) async throws -> ActionResponse {
        guard let token, !token.isEmpty else { throw OrbiPinError.missingCredentials }
        var request = try Self.makeActionRequest(baseURL: baseURL, token: token, action: action)
        request.timeoutInterval = timeout
        return try await send(request, as: ActionResponse.self, expecting: [200, 202])
    }

    /// The server resolves the stored action against this device. No program,
    /// surface, action parameters or endpoint may be supplied by the alert.
    public func submitNotificationAction(notificationId: UUID) async throws {
        let body = try JSONEncoder().encode(["notificationId": notificationId.uuidString.lowercased()])
        let request = try authorizedRequest(method: "POST", path: "/api/v1/device/notification-actions", body: body)
        try await sendNoContent(request, expectedStatus: 204)
    }

    // MARK: - Transport

    private func authorizedRequest(method: String, path: String, body: Data? = nil) throws -> URLRequest {
        guard let token, !token.isEmpty else { throw OrbiPinError.missingCredentials }
        return try Self.makeRequest(baseURL: baseURL, token: token, method: method, path: path, body: body, timeout: timeout)
    }

    private func perform(_ request: URLRequest) async throws -> (Data, URLResponse) {
        do {
            var outgoing = request
            outgoing.timeoutInterval = timeout
            return try await session.data(for: outgoing, delegate: DeviceEndpointPolicy.shared)
        } catch let error as OrbiPinError {
            throw error
        } catch {
            throw OrbiPinError.transport(error.localizedDescription)
        }
    }

    func send<T: Decodable>(_ request: URLRequest, as type: T.Type, expecting: Set<Int>) async throws -> T {
        let (data, response) = try await perform(request)
        guard let http = response as? HTTPURLResponse else { throw OrbiPinError.invalidResponse }
        guard expecting.contains(http.statusCode) else {
            throw parseError(status: http.statusCode, data: data)
        }
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            throw OrbiPinError.decoding(String(describing: error))
        }
    }

    func sendNoContent(_ request: URLRequest, expectedStatus: Int? = nil) async throws {
        let (data, response) = try await perform(request)
        guard let http = response as? HTTPURLResponse else { throw OrbiPinError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            throw parseError(status: http.statusCode, data: data)
        }
        if let expectedStatus, http.statusCode != expectedStatus {
            throw OrbiPinError.invalidResponse
        }
    }

    private func parseError(status: Int, data: Data) -> OrbiPinError {
        if let envelope = try? JSONDecoder().decode(APIErrorEnvelope.self, from: data) {
            return .server(status: status, code: envelope.error.code, message: envelope.error.message)
        }
        return .server(status: status, code: "http_\(status)", message: "")
    }
}

/// Neither Apple proofs nor API credentials should follow redirects.
final class DeviceEndpointPolicy: NSObject, URLSessionTaskDelegate {
    static let shared = DeviceEndpointPolicy()

    func urlSession(
        _ session: URLSession, task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}
