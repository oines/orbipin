import Foundation

final class WidgetHTTP: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }

    static func fetch(_ fields: WidgetRuntime.State, hosts: [String]) async throws -> JSONValue {
        guard case .string(let address) = fields["url"], address.utf8.count <= 4096,
              let url = URL(string: address), url.scheme == "https", let host = url.host?.lowercased(),
              hosts.contains(host), url.port == nil || url.port == 443, url.user == nil, url.password == nil,
              host.range(of: #"^([a-z0-9-]+\.)+[a-z]{2,63}$"#, options: .regularExpression) != nil,
              !host.hasSuffix(".local"), !host.hasSuffix(".internal"), !host.hasSuffix(".localhost")
        else { throw WidgetFailure.denied }
        var request = URLRequest(url:url)
        if case .string(let method) = fields["method"] {
            guard ["GET","POST","PUT","PATCH","DELETE"].contains(method) else { throw WidgetFailure.denied }
            request.httpMethod = method
        }
        if case .object(let headers) = fields["headers"] {
            for (key,value) in headers {
                guard ["accept","content-type","if-none-match","if-modified-since"].contains(key.lowercased()),
                      case .string(let text) = value, text.rangeOfCharacter(from:.controlCharacters) == nil
                else { throw WidgetFailure.denied }
                request.setValue(text,forHTTPHeaderField:key)
            }
        }
        if case .string(let body) = fields["body"] { request.httpBody = Data(body.utf8) }
        let config = URLSessionConfiguration.ephemeral
        config.urlCredentialStorage = nil
        config.httpCookieStorage = nil
        config.urlCache = nil
        config.timeoutIntervalForRequest = 4
        config.timeoutIntervalForResource = 6
        let client = URLSession(configuration: config, delegate:WidgetHTTP(), delegateQueue:nil)
        defer { client.invalidateAndCancel() }
        let (bytes,response) = try await client.bytes(for:request)
        guard let http = response as? HTTPURLResponse else { throw WidgetFailure.invalid }
        var body = Data()
        for try await byte in bytes {
            guard body.count < 256 * 1024 else { throw WidgetFailure.invalid }
            body.append(byte)
        }
        return .object(["status":.number(Double(http.statusCode)),"body":.string(String(decoding:body,as:UTF8.self))])
    }
}
