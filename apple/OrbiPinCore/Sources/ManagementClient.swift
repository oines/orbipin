import Foundation

/// Only the main app creates this client, using a device-bound management
/// proof. Neither the client nor its proof is placed in shared preferences.
public struct ManagementClient: Sendable {
    private let http: OrbiPinClient
    public var baseURL: URL { http.baseURL }

    public init(baseURL: URL, token: String, session: URLSession? = nil) {
        http = OrbiPinClient(baseURL: baseURL, token: token, session: session)
    }

    private func request(_ method: String, _ path: String, body: Data? = nil,
                         query: [URLQueryItem] = []) throws -> URLRequest {
        try OrbiPinClient.makeRequest(baseURL: baseURL, token: http.token, method: method,
                                     path: "/api/v1/" + path, queryItems: query, body: body)
    }

    func resource(_ collection: String, _ id: String) throws -> String {
        guard !id.isEmpty, id != ".", id != "..", !id.contains("/") else { throw OrbiPinError.invalidURL }
        return collection + "/" + id
    }

    func get<Response: Decodable>(_ path: String, query: [URLQueryItem] = []) async throws -> Response {
        try await http.send(request("GET", path, query: query), as: Response.self, expecting: [200])
    }

    func post<Response: Decodable>(_ path: String, body: Data? = nil) async throws -> Response {
        try await http.send(request("POST", path, body: body), as: Response.self, expecting: [200, 201, 202])
    }

    func change<Body: Encodable>(_ method: String, _ path: String, _ body: Body) async throws {
        let data = try JSONEncoder().encode(body)
        try await http.sendNoContent(request(method, path, body: data))
    }

    func delete(_ path: String) async throws {
        try await http.sendNoContent(request("DELETE", path))
    }

}

extension ManagementClient {
    public func agents() async throws -> [AgentAccess] {
        struct List: Decodable { let tokens: [AgentAccess] }
        let list: List = try await get("tokens")
        return list.tokens
    }

    public func createAgent(name: String) async throws -> String {
        try await createAgentEnrollment(name: name).prompt
    }

    /// Only the creation response includes a private prompt. Keep the ID to
    /// check first use of this exact grant, even for identical agent names.
    public func createAgentEnrollment(name: String) async throws -> (id: String, prompt: String) {
        struct Response: Decodable { let id, prompt: String }
        var req = try request("POST", "tokens", body: JSONEncoder().encode(["name": name]))
        let language = Locale.current.language.languageCode?.identifier == "zh" ? "zh-Hans" : "en"
        req.setValue(language, forHTTPHeaderField: "Accept-Language")
        let response = try await http.send(req, as: Response.self, expecting: [201])
        return (response.id, response.prompt)
    }

    public func revokeAgent(id: String) async throws {
        try await delete(resource("tokens", id))
    }

    public func devices() async throws -> [Device] {
        struct List: Decodable { let devices: [Device] }
        let list: List = try await get("devices")
        return list.devices
    }

    public func renameDevice(id: String, name: String) async throws {
        try await change("PATCH", resource("devices", id), ["name": name])
    }

    public func revokeDevice(id: String) async throws {
        try await delete(resource("devices", id))
    }

    public func credentials() async throws -> [CredentialInfo] {
        struct List: Decodable { let secrets: [CredentialInfo] }
        let list: List = try await get("secrets")
        return list.secrets
    }

    public func saveCredential(name: String, value: String) async throws {
        try await change("PUT", resource("secrets", name), ["value": value])
    }

    public func deleteCredential(name: String) async throws {
        try await delete(resource("secrets", name))
    }

    public func surfaces(cardID: String? = nil, programID: String? = nil, limit: Int = 20) async throws -> [Surface] {
        struct List: Decodable { let surfaces: [Surface] }
        var query = [URLQueryItem(name: "limit", value: String(limit))]
        if let cardID, !cardID.isEmpty {
            query.append(URLQueryItem(name: "cardId", value: cardID))
        }
        if let programID, !programID.isEmpty {
            query.append(URLQueryItem(name: "programId", value: programID))
        }
        let list: List = try await get("surfaces", query: query)
        return list.surfaces
    }
}
