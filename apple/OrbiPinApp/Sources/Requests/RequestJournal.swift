import Foundation
import OrbiPinCore

/// Only this installation can retry a confirmed result. Never re-run a mutation
/// after a crash, even if it happened between the system write and its receipt.
struct RequestJournal {
    struct Entry: Codable, Equatable {
        let deviceID, requestID: String
        let until: Date
        var receipt: DeviceReceipt?
    }

    private let directory: URL

    init(directory: URL = URL.applicationSupportDirectory.appending(path: "DeviceRequests")) {
        self.directory = directory
    }

    private func file(_ id: String) throws -> URL {
        guard let uuid = UUID(uuidString: id) else { throw OrbiPinError.invalidURL }
        return directory.appending(path: uuid.uuidString + ".json")
    }

    func record(_ entry: Entry) throws {
        let target = try file(entry.requestID)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var folder = directory
        var properties = URLResourceValues()
        properties.isExcludedFromBackup = true
        try folder.setResourceValues(properties)
        try JSONEncoder().encode(entry).write(to: target, options: [.atomic, .completeFileProtection])
    }

    func contains(_ id: String) throws -> Bool {
        try FileManager.default.fileExists(atPath: file(id).path)
    }

    func discard(_ id: String) {
        try? FileManager.default.removeItem(at: file(id))
    }

    func clear() { try? FileManager.default.removeItem(at: directory) }

    func pending(deviceID: String, now: Date = .now) -> [Entry] {
        guard let files = try? FileManager.default.contentsOfDirectory(at: directory,
                                              includingPropertiesForKeys: nil) else { return [] }
        return files.compactMap { file in
            guard file.pathExtension == "json", let data = try? Data(contentsOf: file),
                  let entry = try? JSONDecoder().decode(Entry.self, from: data) else { return nil }
            guard entry.deviceID == deviceID, entry.until > now else {
                try? FileManager.default.removeItem(at: file)
                return nil
            }
            return entry
        }
    }
}

/// The peer receives only selected query rows. A deliberately empty selection
/// is different from a query with no matches, which may be shared as [].
struct RequestSubmission {
    enum Selection {
        case read(JSONValue)
        case write([DeviceRequest.Parameters], Set<Int>)
    }

    let request: DeviceRequest
    let selection: Selection

    static func sharedRows(_ rows: [DeviceRequest.Parameters], selected: Set<Int>, omitted: Set<String>) -> JSONValue {
        .array(rows.indices.filter { selected.contains($0) }.map { index in
            .object(rows[index].filter { !omitted.contains($0.key) })
        })
    }

    /// Include the claim envelope and JSON escapes when measuring. Never send
    /// a truncated result or claim a query the server cannot accept.
    static func fits(_ data: JSONValue) -> Bool {
        let example = DeviceReceipt(claimId: UUID().uuidString, status: "completed", data: data)
        guard let encoded = try? JSONEncoder().encode(example) else { return false }
        return encoded.count <= 1 << 20
    }

    @MainActor
    func run(claimID: String, execute: (String, DeviceRequest.Parameters) async throws -> JSONValue) async -> DeviceReceipt {
        switch selection {
        case .read(let result):
            return DeviceReceipt(claimId: claimID, status: "completed", data: result)
        case .write(let inputs, let selection):
            var results: [JSONValue] = []
            var count = 0
            for (index, params) in inputs.enumerated() {
                var row: DeviceRequest.Parameters = ["index": .number(Double(index))]
                if selection.contains(index) {
                    do {
                        let data = try await execute(request.type, params)
                        if request.items == nil {
                            let warned = data.hasRequestWarning
                            return DeviceReceipt(claimId: claimID, status: warned ? "partial" : "completed", data: data)
                        }
                        row["status"] = .string(data.hasRequestWarning ? "partial" : "completed")
                        row["data"] = data
                        count += 1
                    } catch {
                        let code = (error as? NativeOperationError)?.rawValue ?? "operation_failed"
                        if request.items == nil {
                            return DeviceReceipt(claimId: claimID, status: "failed", error: code)
                        }
                        row["status"] = .string("failed")
                        row["error"] = .string(code)
                    }
                } else {
                    row["status"] = .string("skipped")
                }
                results.append(.object(row))
            }
            let partial = results.contains { value in
                if case .object(let item) = value { return item.textValue("status") == "partial" }
                return false
            }
            return DeviceReceipt(claimId: claimID, status: count == inputs.count && !partial ? "completed" : count == 0 ? "failed" : "partial",
                                 data: .array(results), error: count == 0 ? "operation_failed" : nil)
        }
    }
}

extension JSONValue {
    var hasRequestWarning: Bool {
        if case .object(let fields) = self { return fields["warning"] != nil }
        return false
    }
}
