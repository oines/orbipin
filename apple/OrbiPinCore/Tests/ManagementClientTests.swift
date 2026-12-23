import XCTest
@testable import OrbiPinCore

/// One independent script per ephemeral session so parallel tests never
/// replace another test's request handler or contact an external server.
private struct Exchange {
    let method: String
    let path: String
    let query: [String: String]
    let body: String?
    let status: Int
    let response: String

    init(_ method: String, _ path: String, query: [String: String] = [:],
         body: String? = nil, status: Int = 200, response: String = "") {
        self.method = method
        self.path = path
        self.query = query
        self.body = body
        self.status = status
        self.response = response
    }

    func check(_ request: URLRequest) throws {
        let url = try XCTUnwrap(request.url)
        let components = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false))
        XCTAssertEqual(request.httpMethod, method)
        XCTAssertEqual(components.scheme, "https")
        XCTAssertEqual(components.path, "/team/orbipin/api/v1/" + path)
        XCTAssertNil(components.fragment)
        XCTAssertNil(components.user)
        XCTAssertNil(components.password)
        XCTAssertEqual(components.queryItems?.count ?? 0, query.count)
        for (key, value) in query {
            XCTAssertEqual(components.queryItems?.first { $0.name == key }?.value, value)
        }
        let credential = path == "device/notification-actions" || path.hasPrefix("cards/") ? "device-proof" : "management-proof"
        let authorization = path.hasPrefix("auth/") ? nil : "Bearer " + credential
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), authorization)
        XCTAssertEqual(request.value(forHTTPHeaderField: "Accept"), "application/json")

        let bytes = try Self.readBody(request)
        guard let body else {
            XCTAssertTrue(bytes.isEmpty, "Unexpected body on \(method) \(path)")
            return
        }
        XCTAssertTrue(request.value(forHTTPHeaderField: "Content-Type")?.hasPrefix("application/json") == true)
        let decoder = JSONDecoder()
        XCTAssertEqual(try decoder.decode(JSONValue.self, from: bytes),
                       try decoder.decode(JSONValue.self, from: Data(body.utf8)))
    }

    // URLSession can replace httpBody with an InputStream before URLProtocol sees it.
    private static func readBody(_ request: URLRequest) throws -> Data {
        if let body = request.httpBody { return body }
        guard let stream = request.httpBodyStream else { return Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 1024)
        while true {
            let count = stream.read(&buffer, maxLength: buffer.count)
            guard count >= 0 else { throw stream.streamError ?? OrbiPinError.invalidResponse }
            if count == 0 { return data }
            data.append(contentsOf: buffer.prefix(count))
        }
    }
}

private final class ManagementStub: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    private static var scripts: [String: [Exchange]] = [:]

    static func install(_ exchanges: [Exchange], host: String) {
        lock.withLock { scripts[host] = exchanges }
    }

    static func finish(host: String) {
        let pending = lock.withLock { scripts.removeValue(forKey: host) ?? [] }
        XCTAssertEqual(pending.map { "\($0.method) \($0.path)" }, [], "Some expected requests were never sent")
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        do {
            let url = try XCTUnwrap(request.url)
            let host = try XCTUnwrap(url.host)
            let next = Self.lock.withLock { () -> Exchange? in
                guard Self.scripts[host]?.isEmpty == false else { return nil }
                return Self.scripts[host]?.removeFirst()
            }
            let exchange = try XCTUnwrap(next, "Unexpected request")
            try exchange.check(request)
            let response = try XCTUnwrap(HTTPURLResponse(url: url, statusCode: exchange.status,
                                                         httpVersion: "HTTP/1.1",
                                                         headerFields: ["Content-Type": "application/json"]))
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            if !exchange.response.isEmpty {
                client?.urlProtocol(self, didLoad: Data(exchange.response.utf8))
            }
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }
}

final class ManagementClientTests: XCTestCase {
    private func transport(_ exchanges: [Exchange]) throws -> (URL, URLSession) {
        let host = UUID().uuidString.lowercased() + ".example.test"
        let url = try XCTUnwrap(URL(string: "https://\(host)/team/orbipin/"))
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [ManagementStub.self]
        let session = URLSession(configuration: configuration)
        ManagementStub.install(exchanges, host: host)
        addTeardownBlock {
            session.invalidateAndCancel()
            ManagementStub.finish(host: host)
        }
        return (url, session)
    }

    func testLiveActivityRegistrationOriginAndTokenRotation() async throws {
        let (url, session) = try transport([
            Exchange("POST", "device/live-activities",
                     body: #"{"surfaceId":"s","activityId":"a","pushToken":"first","origin":"observed"}"#, status: 204),
            Exchange("POST", "device/live-activities",
                     body: #"{"surfaceId":"s","activityId":"b","pushToken":"second","origin":"local"}"#, status: 204),
            Exchange("POST", "device/live-activities",
                     body: #"{"surfaceId":"s","activityId":"a","pushToken":"third"}"#, status: 204),
        ])
        let client = OrbiPinClient(baseURL: url, token: "management-proof", session: session)
        try await client.registerLiveActivity(surfaceId: "s", activityId: "a", pushToken: "first", origin: .observed)
        try await client.registerLiveActivity(surfaceId: "s", activityId: "b", pushToken: "second", origin: .local)
        try await client.registerLiveActivity(surfaceId: "s", activityId: "a", pushToken: "third")
    }

    func testNotificationActionUsesOnlyDeviceCredentialAndOpaqueID() async throws {
        let id = UUID()
        let body = #"{"notificationId":"\#(id.uuidString.lowercased())"}"#
        let (url, session) = try transport([
            Exchange("POST", "device/notification-actions", body: body, status: 204),
            Exchange("POST", "device/notification-actions", body: body, status: 404),
            Exchange("POST", "device/notification-actions", body: body, status: 200),
        ])
        do {
            try await OrbiPinClient(baseURL: url, session: session).submitNotificationAction(notificationId: id)
            XCTFail("no credentials")
        } catch OrbiPinError.missingCredentials {}
        let client = OrbiPinClient(baseURL: url, token: "device-proof", session: session)
        try await client.submitNotificationAction(notificationId: id)
        do {
            try await client.submitNotificationAction(notificationId: id)
            XCTFail("expired notification")
        } catch OrbiPinError.server(status: 404, code: _, message: _) {}
        do {
            try await client.submitNotificationAction(notificationId: id)
            XCTFail("only 204 confirms dispatch")
        } catch OrbiPinError.invalidResponse {}
    }

    private func client(_ exchanges: [Exchange]) throws -> ManagementClient {
        let (url, session) = try transport(exchanges)
        return ManagementClient(baseURL: url, token: "management-proof", session: session)
    }

    func testRemoveWidgetNeverTargetsTheAutomation() async throws {
        let (url, session) = try transport([
            Exchange("DELETE","cards/card_1",query:["scope":"widget"],status:204),
            Exchange("DELETE","cards/srf_legacy",query:["scope":"widget"],status:204)
        ])
        let http = OrbiPinClient(baseURL:url, token:"device-proof",session:session)
        try await http.removeCard("card_1")
        try await http.removeCard("srf_legacy")
    }

    func testStarterInstallsExactlyOneWidgetWithoutStartingAProgram() async throws {
        for kind in StarterCard.Kind.allCases {
            let example = StarterCard(id:kind, language:.zh)
            var surface = example.card.primary
            surface.id = "srf_local"
            surface.cardId = surface.id
            let payload = String(decoding:try JSONEncoder().encode(example),as:UTF8.self)
            let response = String(decoding:try JSONEncoder().encode(surface),as:UTF8.self)
            let api = try client([Exchange("POST","surfaces",body:payload,status:201,response:response)])
            let installed = try await api.installStarter(example)
            XCTAssertEqual(installed.id,"srf_local")
            XCTAssertNil(installed.programId)
            XCTAssertEqual(installed.script, example.card.primary.script)
            XCTAssertNotNil(installed.script)
        }
    }

    func testSignInUsesAnAnonymousChallengeAndNeverSendsADeviceCredential() async throws {
        let (url, session) = try transport([
            Exchange("POST", "auth/apple/challenge", response: #"{"nonce":"from-service"}"#),
            Exchange("POST", "auth/apple", body: #"""
            {"identityToken":"jwt","authorizationCode":"code","nonce":"from-service",
             "device":{"name":"iPhone","platform":"ios","model":"iPhone","osVersion":"26",
                       "capabilities":{"widgets":true,"menuBar":false}}}
            """#, response: #"""
            {"device":{"name":"iPhone","platform":"ios","id":"local","isAdmin":true},
             "token":"device","managementToken":"private"}
            """#)
        ])
        let http = OrbiPinClient(baseURL: url, token: "must-not-be-sent", session: session)
        let nonce = try await http.appleChallenge()
        let proof = try AppleProof(identityToken: Data("jwt".utf8), authorizationCode: Data("code".utf8), nonce: nonce)
        let device = DeviceRegistration(name: "iPhone", platform: "ios", model: "iPhone", osVersion: "26",
                                        capabilities: DeviceCapabilities(widgets: true, menuBar: false))
        let result = try await http.signIn(with: proof, device: device)
        XCTAssertEqual(result.device.id, "local")
        XCTAssertEqual(result.token, "device")
        XCTAssertEqual(result.managementToken, "private")
    }

    func testDeletionRequiresBothManagementTokenAndFreshAppleAuthorization() async throws {
        let api = try client([
            Exchange("DELETE", "account", body: #"{"identityToken":"jwt","authorizationCode":"code","nonce":"fresh"}"#,
                     status: 204)
        ])
        let jwt = Data("jwt".utf8), code = Data("code".utf8)
        XCTAssertThrowsError(try AppleProof(identityToken: jwt, authorizationCode: code, nonce: ""))
        XCTAssertThrowsError(try AppleProof(identityToken: jwt, authorizationCode: nil, nonce: "fresh"))
        XCTAssertThrowsError(try AppleProof(identityToken: nil, authorizationCode: code, nonce: "fresh"))
        try await api.deleteAccount(confirmedBy: AppleProof(identityToken: jwt, authorizationCode: code, nonce: "fresh"))
    }

    func testAgentPromptIsReturnedOnlyByCreationAndRevocationTargetsItsID() async throws {
        let api = try client([
            Exchange("POST", "tokens", body: #"{"name":"Planner"}"#, status: 201,
                     response: #"{"id":"agt-a","prompt":"Install\nhttps://example.test/s/demo/SKILL.md","token":"ignored"}"#),
            Exchange("GET", "tokens", response: #"""
            {"tokens":[{"id":"agt-a","name":"Planner","kind":"agent","createdAt":"2026-01-01T14:00:00Z",
                        "lastUsedAt":"2026-01-02T14:00:00Z","revokedAt":null}]}
            """#),
            Exchange("DELETE", "tokens/agt-a", status: 204),
        ])
        let prompt = try await api.createAgent(name: "Planner")
        XCTAssertEqual(prompt, "Install\nhttps://example.test/s/demo/SKILL.md")
        let agents = try await api.agents()
        let agent = try XCTUnwrap(agents.first)
        XCTAssertEqual(agent.lastUsedAt, "2026-01-02T14:00:00Z")
        XCTAssertNil(agent.revokedAt)
        try await api.revokeAgent(id: agent.id)
    }

    func testAgentCreationDoesNotFallBackToCopyingARawToken() async throws {
        let api = try client([
            Exchange("POST", "tokens", body: #"{"name":"Planner"}"#, status: 201,
                     response: #"{"id":"agt-a","token":"legacy-token"}"#),
        ])
        do {
            _ = try await api.createAgent(name: "Planner")
            XCTFail("An incomplete response must not produce a prompt")
        } catch OrbiPinError.decoding {
            // A legacy server did not supply a private Skill prompt.
        }
    }

    func testRevokedManagementAccessIsNotTreatedAsAnEmptyCredentialList() async throws {
        let api = try client([
            Exchange("GET", "secrets", status: 403,
                     response: #"{"error":{"code":"forbidden","message":"Administrator required"}}"#),
        ])
        do {
            _ = try await api.credentials()
            XCTFail("Expected access denial")
        } catch {
            XCTAssertEqual(error as? OrbiPinError,
                           .server(status: 403, code: "forbidden", message: "Administrator required"))
        }
    }

    func testCredentialsKeepValuesInWriteBodiesAndVersionGrantsUseOnlyNames() async throws {
        let api = try client([
            Exchange("PUT", "secrets/SERVICE_KEY", body: #"{"value":"a?b&=+ 密钥"}"#, status: 204),
            Exchange("GET", "secrets", response: #"{"secrets":[{"name":"SERVICE_KEY","updatedAt":"now"}]}"#),
            Exchange("GET", "programs/p1/grants", response: #"{"version":4,"secrets":[]}"#),
            Exchange("PUT", "programs/p1/grants", body: #"{"version":4,"secrets":["SERVICE_KEY"]}"#),
            Exchange("PUT", "programs/p1/grants", body: #"{"version":4,"secrets":[]}"#),
            Exchange("DELETE", "secrets/SERVICE_KEY", status: 204),
        ])
        try await api.saveCredential(name: "SERVICE_KEY", value: "a?b&=+ 密钥")
        let credentials = try await api.credentials()
        XCTAssertEqual(credentials.map(\.id), ["SERVICE_KEY"])
        let grants = try await api.grants(id: "p1")
        XCTAssertTrue(grants.secrets.isEmpty)
        try await api.saveGrants(id: "p1", version: grants.version, secrets: credentials.map(\.name))
        try await api.saveGrants(id: "p1", version: grants.version, secrets: [])
        try await api.deleteCredential(name: "SERVICE_KEY")
    }

    func testProgramListAndDetailAllowProgramsWithoutCardsOrDescriptions() async throws {
        let basic = #"""
        "id":"p1","name":"reminder","createdAt":"then","updatedAt":"current","latestVersion":2,
        "permissions":{"notifications":true},"triggers":[]
        """#
        let details = #"""
        {\#(basic),"enabled":true,"displayName":"Reminder","symbol":"bell","behaviors":["Notify once."]}
        """#
        let api = try client([
            Exchange("GET", "programs", response: #"{"programs":[{\#(basic),"enabled":false}]}"#),
            Exchange("GET", "programs/p1", response: details),
            Exchange("PATCH", "programs/p1", body: #"{"enabled":false,"expectedUpdatedAt":"current"}"#),
            Exchange("DELETE", "programs/p1", status: 204),
        ])
        let programs = try await api.programs()
        let listed = try XCTUnwrap(programs.first)
        XCTAssertNil(listed.displayName)
        XCTAssertNil(listed.actions)
        XCTAssertNil(listed.behaviors)
        XCTAssertFalse(listed.enabled)
        XCTAssertTrue(listed.cards(in: []).isEmpty)
        let current = try await api.program(id: listed.id)
        XCTAssertEqual(current.displayName, "Reminder")
        XCTAssertEqual(current.symbol, "bell")
        XCTAssertEqual(current.behaviors, ["Notify once."])
        XCTAssertEqual(current.permissions.notifications, true)
        XCTAssertNil(current.nextRun)
        try await api.setEnabled(id: current.id, enabled: false, expectedUpdatedAt: current.updatedAt)
        try await api.deleteProgram(id: current.id)
    }

    func testProgramCardsActionLabelsAndNextRunUseObservedState() throws {
        let fields = #"""
        "id":"p1","name":"test","createdAt":"then","updatedAt":"current","latestVersion":1,
        "permissions":{"surfaces":true},"behaviors":["Daily at noon"],
        "actions":{"count":"Add one","check":"Mark an item","next":"Advance"},
        "triggers":[
          {"id":"off","kind":"cron","enabled":false,"config":{},"nextRunAt":"2027-01-01T00:00:00Z"},
          {"id":"tick","kind":"interval","enabled":true,"config":{},"nextRunAt":"2027-01-02T08:00:00Z"},
          {"id":"mid","kind":"cron","enabled":true,"config":{},"nextRunAt":"2027-01-02T07:00:00Z"}
        ]
        """#
        let decoder = JSONDecoder()
        let program = try decoder.decode(AutomationProgram.self, from: Data(#"{\#(fields),"enabled":true}"#.utf8))
        let off = try decoder.decode(AutomationProgram.self, from: Data(#"{\#(fields),"enabled":false}"#.utf8))
        XCTAssertEqual(program.nextRun, ServerDate.parse("2027-01-02T07:00:00Z"))
        XCTAssertNil(off.nextRun)
        let members = try decoder.decode([Surface].self, from: Data(#"""
        [
          {"id":"a","programId":"p1","title":"Count","presentations":["widget"],"status":"active",
           "version":1,"createdAt":"a","updatedAt":"now","view":{"version":2,
           "root":{"type":"button","label":"+1","actionId":"count"},
           "variants":{"widgetSmall":{"type":"button","label":"+1","actionId":"count"}}}},
          {"id":"b","programId":"p1","title":"List","presentations":["widget"],"status":"active",
           "version":1,"createdAt":"b","updatedAt":"now","view":{"version":2,"root":{"type":"vstack","children":[
           {"type":"toggle","label":"A","actionId":"check","isOn":false},
           {"type":"toggle","label":"B","actionId":"check","isOn":false}]}}},
          {"id":"c","programId":"p2","title":"Other","presentations":["widget"],"status":"active",
           "version":1,"createdAt":"c","updatedAt":"now","view":{"version":2,
           "root":{"type":"button","label":"Private","actionId":"next"}}}
        ]
        """#.utf8))
        let cards = Card.group(members)
        XCTAssertEqual(program.cards(in: cards).map(\.id), ["a", "b"])
        let notes = program.actionNotes(in: cards)
        XCTAssertEqual(notes.map(\.text), ["Add one", "Mark an item", "Advance"])
        XCTAssertEqual(notes.map(\.label), ["+1", nil, nil])
        XCTAssertEqual(off.cards(in: cards).count, 2)
    }

    func testNotificationPermissionRequiresOptInAndPreservesExplicitFalse() throws {
        let decoder = JSONDecoder()
        let legacy = try decoder.decode(CardPermissions.self, from: Data("{}".utf8))
        XCTAssertNil(legacy.notifications)
        XCTAssertTrue(legacy.isEmpty)
        for value in [false, true] {
            let raw = Data(#"{"notifications":\#(value)}"#.utf8)
            let permissions = try decoder.decode(CardPermissions.self, from: raw)
            XCTAssertEqual(permissions.notifications, value)
            XCTAssertEqual(permissions.isEmpty, !value)
            XCTAssertEqual(try JSONEncoder().encode(permissions), raw)
        }
    }

    func testVersionConflictsAreSurfacedWithoutRetryingOrOverwritingChanges() async throws {
        let conflict = #"{"error":{"code":"version_changed","message":"Review the new version"}}"#
        let expected = OrbiPinError.server(status: 409, code: "version_changed", message: "Review the new version")
        let api = try client([
            Exchange("PATCH", "programs/p1", body: #"{"enabled":true,"expectedUpdatedAt":"old"}"#,
                     status: 409, response: conflict),
            Exchange("PUT", "programs/p1/grants", body: #"{"secrets":["KEY"],"version":2}"#,
                     status: 409, response: conflict),
        ])
        do {
            try await api.setEnabled(id: "p1", enabled: true, expectedUpdatedAt: "old")
            XCTFail("A stale edit must fail")
        } catch { XCTAssertEqual(error as? OrbiPinError, expected) }
        do {
            try await api.saveGrants(id: "p1", version: 2, secrets: ["KEY"])
            XCTFail("A stale credential approval must fail")
        } catch { XCTAssertEqual(error as? OrbiPinError, expected) }
    }

    func testRunReturnsJobIDAndHistoryPreservesFiltersAndCursor() async throws {
        let api = try client([
            Exchange("POST", "programs/p1/run", status: 202, response: #"{"jobId":"job1"}"#),
            Exchange("GET", "events", query: ["limit": "50"], response: #"{"events":[]}"#),
            Exchange("GET", "events",
                     query: ["programId": "p1", "before": "cursor&next=2", "type": "program.run", "limit": "10"],
                     response: #"{"events":[{"id":"evt","type":"program.run","data":{"jobId":"job1"}}]}"#),
        ])
        let job = try await api.run(id: "p1")
        XCTAssertEqual(job, "job1")
        let all = try await api.events()
        XCTAssertTrue(all.isEmpty)
        let page = try await api.events(programID: "p1", before: "cursor&next=2", type: "program.run", limit: 10)
        XCTAssertEqual(page.first?.data, .object(["jobId": .string(job)]))
    }

    func testDeviceManagement() async throws {
        let api = try client([
            Exchange("GET", "devices", response: #"""
            {"devices":[{"id":"d1","name":"Phone","platform":"ios","isAdmin":false,"canManage":true}]}
            """#),
            Exchange("PATCH", "devices/d1", body: #"{"name":"Work phone"}"#),
            Exchange("DELETE", "devices/d1", status: 204),
        ])
        let devices = try await api.devices()
        let device = try XCTUnwrap(devices.first)
        XCTAssertEqual(device.isAdmin, false)
        XCTAssertEqual(device.canManage, true)
        try await api.renameDevice(id: device.id, name: "Work phone")
        try await api.revokeDevice(id: device.id)
    }

    func testInvalidResourceIDsAreRejectedBeforeSendingARequest() async throws {
        let api = try client([])
        for id in ["", ".", "..", "two/segments"] {
            do {
                _ = try await api.program(id: id)
                XCTFail("Expected a single resource ID")
            } catch { XCTAssertEqual(error as? OrbiPinError, .invalidURL) }
        }
    }
}

extension ManagementClientTests {
    func testMultiDeviceRegistrationAndExplicitPreviewOptIn() async throws {
        let api = try client([
            Exchange("POST", "device/requests/register", body: #"{"version":2,"kinds":["timer.start"],"quick":[]}"#, status: 204),
            Exchange("POST", "device/requests/register", body: #"{"version":2,"kinds":["timer.start"],"quick":["timer.start"]}"#, status: 204)
        ])
        try await api.registerRequests(kinds: ["timer.start"], quick: [])
        try await api.registerRequests(kinds: ["timer.start"], quick: ["timer.start"])
    }

    func testRequestsAreLookedUpClaimedAndResolvedOnlyWithManagementProof() async throws {
        let id = UUID().uuidString.lowercased()
        let claim = UUID().uuidString.lowercased()
        func item(_ status: String) -> String {
            #"{"id":"\#(id)","type":"timer.start","source":"CI","sourceType":"program","status":"\#(status)","reason":"tea","expiresAt":"2099-12-22T08:00:00Z","params":{"durationSeconds":60}}"#
        }
        let result = DeviceReceipt(claimId: claim, status: "completed", data: .object(["id": .string("local")]))
        let api = try client([
            Exchange("POST", "device/requests/register",
                     body: #"{"version":1,"kinds":["timer.start"]}"#, status: 204),
            Exchange("GET", "device/requests", response: #"{"requests":[\#(item("pending"))]}"#),
            Exchange("GET", "device/requests/" + id, response: item("pending")),
            Exchange("POST", "device/requests/" + id + "/claim", body: #"{"claimId":"\#(claim)"}"#, response: item("executing")),
            Exchange("POST", "device/requests/" + id + "/result",
                     body: #"{"claimId":"\#(claim)","status":"completed","data":{"id":"local"}}"#, response: item("completed"))
        ])
        do {
            _ = try await api.deviceRequest(id: "../other")
            XCTFail("unsafe request identifier")
        } catch OrbiPinError.invalidURL {}
        try await api.registerRequests(kinds: ["timer.start"])
        let list = try await api.pendingRequests()
        let request = try await api.deviceRequest(id: id)
        XCTAssertTrue(request.isPending)
        XCTAssertEqual(list, [request])
        let claimed = try await api.claimRequest(id: id, claimId: claim)
        XCTAssertEqual(claimed.status, "executing")
        XCTAssertFalse(claimed.isPending)
        let resolved = try await api.resolveRequest(id: id, receipt: result)
        XCTAssertEqual(resolved.status, "completed")
    }

    func testRequestPermissionIsVisibleWithoutOtherPermissionsAndOptionalOnOldVersions() throws {
        XCTAssertFalse(try JSONDecoder().decode(CardPermissions.self, from: Data(#"{"requests":true}"#.utf8)).isEmpty)
        XCTAssertTrue(try JSONDecoder().decode(CardPermissions.self, from: Data("{}".utf8)).isEmpty)
        XCTAssertEqual(try JSONDecoder().decode(ServerMessage.self, from: Data(#"{"type":"requests.changed"}"#.utf8)),
                       .requestsChanged)
    }
}
