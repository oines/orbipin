import Foundation

/// Device-scoped, one-off requests use the main app's management proof.
/// The agent never receives the proof or a list of devices.
public struct DeviceRequest: Codable, Identifiable, Sendable, Equatable {
    public typealias Parameters = [String: JSONValue]
    public let id, type, source, sourceType, status, reason, expiresAt: String
    public let params: Parameters?
    public let items: [Parameters]?

    public var inputs: [Parameters] { items ?? [params ?? [:]] }
    public var deadline: Date { ServerDate.parse(expiresAt) ?? .distantPast }
    public var isPending: Bool { status == "pending" && deadline > Date() }
}

public struct DeviceReceipt: Codable, Sendable, Equatable {
    public let claimId: String?
    public let status: String
    public let data: JSONValue?
    public let error: String?

    public init(claimId: String? = nil, status: String, data: JSONValue? = nil, error: String? = nil) {
        self.claimId = claimId
        self.status = status
        self.data = data
        self.error = error
    }
}

extension ManagementClient {
    public func registerRequests(kinds: [String]) async throws {
        struct Registration: Encodable { let version = 1; let kinds: [String] }
        try await change("POST", "device/requests/register", Registration(kinds: kinds))
    }

    public func pendingRequests() async throws -> [DeviceRequest] {
        struct List: Decodable { let requests: [DeviceRequest] }
        let result: List = try await get("device/requests")
        return result.requests
    }

    public func deviceRequest(id: String) async throws -> DeviceRequest {
        try await get(requestPath(id))
    }

    public func claimRequest(id: String, claimId: String) async throws -> DeviceRequest {
        try await post(requestPath(id) + "/claim", body: JSONEncoder().encode(["claimId": claimId]))
    }

    public func resolveRequest(id: String, receipt: DeviceReceipt) async throws -> DeviceRequest {
        try await post(requestPath(id) + "/result", body: JSONEncoder().encode(receipt))
    }

    private func requestPath(_ id: String) throws -> String {
        guard UUID(uuidString: id) != nil else { throw OrbiPinError.invalidURL }
        return "device/requests/" + id
    }
}
