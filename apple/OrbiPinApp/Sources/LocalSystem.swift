import CoreLocation
import Foundation
import MapKit
import Network
import OrbiPinCore
import UIKit
import UserNotifications

extension Dictionary where Key == String, Value == JSONValue {
    func coordinate(_ prefix: String = "") throws -> CLLocationCoordinate2D {
        guard let lat = numericValue(prefix.isEmpty ? "latitude" : prefix + "Latitude"),
              let lon = numericValue(prefix.isEmpty ? "longitude" : prefix + "Longitude"),
              abs(lat) <= 90, abs(lon) <= 180 else { throw NativeOperationError.invalid }
        return CLLocationCoordinate2D(latitude: lat, longitude: lon)
    }

    func boundedData() throws -> Data {
        let input = try requiredText("base64")
        guard input.utf8.count <= 54_616 else { throw NativeOperationError.tooLarge }
        guard let data = Data(base64Encoded: input), !data.isEmpty, data.count <= 40 * 1024 else {
            throw NativeOperationError.invalid
        }
        return data
    }

    func limit(_ key: String = "limit", default fallback: Int = 20, max: Int = 100) throws -> Int {
        try self[key] == nil ? fallback : intValue(key, range: 1...max)
    }
}

@MainActor
enum LocalSystem {
    static func perform(_ type: String, _ p: OperationFields, widgetID: String?) async throws -> JSONValue {
        let device = UIDevice.current
        switch type {
        case "device.info":
            return .object(["system": .string(device.systemName), "version": .string(device.systemVersion),
                            "model": .string(device.model), "locale": .string(Locale.current.identifier),
                            "timeZone": .string(TimeZone.current.identifier)])
        case "device.battery":
            let wasMonitoring = device.isBatteryMonitoringEnabled
            device.isBatteryMonitoringEnabled = true
            defer { device.isBatteryMonitoringEnabled = wasMonitoring }
            let state = switch device.batteryState {
            case .charging: "charging"
            case .full: "full"
            case .unplugged: "unplugged"
            default: "unknown"
            }
            return .object(["level": device.batteryLevel < 0 ? .null : .number(Double(device.batteryLevel)),
                            "state": .string(state), "lowPower": .bool(ProcessInfo.processInfo.isLowPowerModeEnabled)])
        case "device.network":
            return try await network()
        case "device.storage":
            // Required reason 85F4.1. Capacity is rendered only in native UI.
            // Never give this data to JS, persistence, logs or a remote caller.
            guard let space = try? URL.applicationSupportDirectory.resourceValues(forKeys: [
                .volumeAvailableCapacityKey, .volumeTotalCapacityKey
            ]), let free = space.volumeAvailableCapacity, let total = space.volumeTotalCapacity else {
                throw NativeOperationError.unsupported
            }
            let message = String(format: nativeString("disk %1$@ %2$@"),
                                 ByteCountFormatter.string(fromByteCount: Int64(free), countStyle: .file),
                                 ByteCountFormatter.string(fromByteCount: Int64(total), countStyle: .file))
            let alert = UIAlertController(title: nativeString("disk"), message: message, preferredStyle: .alert)
            alert.addAction(UIAlertAction(title: String(localized: "common.ok"), style: .default))
            try LocalPresentation.presenter().present(alert, animated: true)
            return .object(["displayed": .bool(true)])
        case "clipboard.copy":
            let text = try p.requiredText("text")
            guard text.utf8.count <= 40 * 1024 else { throw NativeOperationError.tooLarge }
            UIPasteboard.general.string = text
            return .bool(true)
        case "clipboard.paste":
            return try await LocalPresentation.perform(type, p)
        case "haptics.play":
            switch p.textValue("style") ?? "medium" {
            case "light": UIImpactFeedbackGenerator(style: .light).impactOccurred()
            case "medium": UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            case "heavy": UIImpactFeedbackGenerator(style: .heavy).impactOccurred()
            case "success": UINotificationFeedbackGenerator().notificationOccurred(.success)
            case "warning": UINotificationFeedbackGenerator().notificationOccurred(.warning)
            case "error": UINotificationFeedbackGenerator().notificationOccurred(.error)
            default: throw NativeOperationError.invalid
            }
            return .object(["requested": .bool(true)])
        case "notifications.schedule", "notifications.cancel":
            guard let prefix = widgetID, !prefix.isEmpty else { throw NativeOperationError.invalid }
            let id = try p.requiredText("id")
            guard id.utf8.count <= 128 else { throw NativeOperationError.invalid }
            let identifier = notificationID(widgetID: prefix, id: id)
            let center = UNUserNotificationCenter.current()
            if type == "notifications.cancel" {
                center.removePendingNotificationRequests(withIdentifiers: [identifier])
            } else {
                let content = UNMutableNotificationContent()
                content.title = try p.requiredText("title")
                content.body = p.textValue("body") ?? ""
                content.sound = .default
                guard content.title.utf8.count + content.body.utf8.count <= 4096 else { throw NativeOperationError.invalid }
                let after = try p.intValue("delaySeconds", range: 1...31_536_000)
                let trigger = UNTimeIntervalNotificationTrigger(timeInterval: Double(after), repeats: false)
                try await center.add(.init(identifier: identifier, content: content, trigger: trigger))
            }
            return .object(["id": .string(id)])
        case "shortcuts.run":
            var components = URLComponents()
            components.scheme = "shortcuts"
            components.host = "run-shortcut"
            var fields = [URLQueryItem(name: "name", value: try p.requiredText("name"))]
            if let text = p.textValue("text") {
                fields += [.init(name: "input", value: "text"), .init(name: "text", value: text)]
            }
            components.queryItems = fields
            guard let url = components.url, await UIApplication.shared.open(url) else { throw NativeOperationError.unsupported }
            return .object(["opened": .bool(true)])
        default: return try await maps(type, p)
        }
    }

    static func notificationID(widgetID: String, id: String) -> String {
        "orbipin.local.\(widgetID.utf8.count):\(widgetID):\(id)"
    }

    private static func network() async throws -> JSONValue {
        let monitor = NWPathMonitor()
        defer { monitor.cancel() }
        let stream = AsyncStream<JSONValue> { output in
            monitor.pathUpdateHandler = { path in
                let names: [(NWInterface.InterfaceType, String)] = [
                    (.wifi, "wifi"), (.cellular, "cellular"), (.wiredEthernet, "ethernet"), (.loopback, "loopback")
                ]
                let kind = names.first { path.usesInterfaceType($0.0) }?.1 ?? "other"
                output.yield(.object(["interface": .string(kind), "connected": .bool(path.status == .satisfied),
                                      "expensive": .bool(path.isExpensive), "constrained": .bool(path.isConstrained)]))
                output.finish()
            }
            monitor.start(queue: .global(qos: .utility))
        }
        for await value in stream { return value }
        throw CancellationError()
    }

    private static func maps(_ type: String, _ p: OperationFields) async throws -> JSONValue {
        switch type {
        case "maps.geocode", "maps.reverse":
            if #available(iOS 26, *) {
                let items: [MKMapItem]
                if type == "maps.geocode" {
                    guard let req = MKGeocodingRequest(addressString: try p.requiredText("address")) else {
                        throw NativeOperationError.invalid
                    }
                    items = try await req.mapItems
                } else {
                    let point = try p.coordinate()
                    guard let req = MKReverseGeocodingRequest(location: CLLocation(latitude: point.latitude, longitude: point.longitude)) else {
                        throw NativeOperationError.invalid
                    }
                    items = try await req.mapItems
                }
                return .array(items.prefix(10).map(place))
            }
            let geocoder = CLGeocoder()
            let places: [CLPlacemark]
            if type == "maps.geocode" {
                places = try await geocoder.geocodeAddressString(p.requiredText("address"))
            } else {
                let point = try p.coordinate()
                places = try await geocoder.reverseGeocodeLocation(CLLocation(latitude: point.latitude, longitude: point.longitude))
            }
            return .array(places.prefix(10).map { place(MKMapItem(placemark: MKPlacemark(placemark: $0))) })
        case "maps.search":
            let req = MKLocalSearch.Request()
            req.naturalLanguageQuery = try p.requiredText("query")
            let radius = p.numericValue("radius") ?? 5000
            guard radius > 0, radius <= 100_000 else { throw NativeOperationError.invalid }
            req.region = MKCoordinateRegion(center: try p.coordinate(), latitudinalMeters: radius * 2, longitudinalMeters: radius * 2)
            let limit = try p.limit()
            let response = try await MKLocalSearch(request: req).start()
            return .array(response.mapItems.prefix(limit).map(place))
        case "maps.route":
            let req = MKDirections.Request()
            let source = try p.coordinate("from"), destination = try p.coordinate("to")
            if #available(iOS 26, *) {
                req.source = MKMapItem(location: .init(latitude: source.latitude, longitude: source.longitude), address: nil)
                req.destination = MKMapItem(location: .init(latitude: destination.latitude, longitude: destination.longitude), address: nil)
            } else {
                req.source = MKMapItem(placemark: MKPlacemark(coordinate: source))
                req.destination = MKMapItem(placemark: MKPlacemark(coordinate: destination))
            }
            switch p.textValue("transport") ?? "walking" {
            case "walking": req.transportType = .walking
            case "driving": req.transportType = .automobile
            default: throw NativeOperationError.invalid
            }
            guard let route = try await MKDirections(request: req).calculate().routes.first else { throw NativeOperationError.missing }
            return .object(["distanceMeters": .number(route.distance), "durationSeconds": .number(route.expectedTravelTime)])
        default: throw NativeOperationError.unsupported
        }
    }

    private static func place(_ item: MKMapItem) -> JSONValue {
        let coordinate: CLLocationCoordinate2D, address: String?
        if #available(iOS 26, *) {
            coordinate = item.location.coordinate
            address = item.address?.fullAddress
        } else {
            coordinate = item.placemark.coordinate
            address = item.placemark.title
        }
        var result: OperationFields = ["latitude": .number(coordinate.latitude), "longitude": .number(coordinate.longitude)]
        if let name = item.name { result["name"] = .string(name) }
        if let address { result["address"] = .string(address) }
        return .object(result)
    }
}

/// A single foreground fix, using the same freshness and accuracy check as
/// the request review screen. No fallback to an approximate coordinate.
@MainActor
final class LocalPosition: NSObject, @preconcurrency CLLocationManagerDelegate {
    private let manager = CLLocationManager()
    private var awaiting: CheckedContinuation<JSONValue, Error>?

    func read() async throws -> JSONValue {
        let timeout = Task {
            try await Task.sleep(for: .seconds(15))
            finish(.failure(NativeOperationError.timedOut))
        }
        defer { timeout.cancel(); manager.stopUpdatingLocation(); manager.delegate = nil }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                awaiting = continuation
                manager.delegate = self
                manager.desiredAccuracy = kCLLocationAccuracyBest
                manager.requestLocation()
            }
        } onCancel: { Task { @MainActor in self.finish(.failure(CancellationError())) } }
    }

    private func finish(_ result: Result<JSONValue, Error>) {
        awaiting?.resume(with: result)
        awaiting = nil
    }

    func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        guard UIApplication.shared.applicationState == .active, let point = locations.last,
              RequestLocation.canShare(point, accuracy: manager.accuracyAuthorization) else {
            finish(.failure(NativeOperationError.missing))
            return
        }
        finish(.success(.object([
            "latitude": .number(point.coordinate.latitude), "longitude": .number(point.coordinate.longitude),
            "timestamp": .string(ServerDate.string(from: point.timestamp)), "horizontalAccuracy": .number(point.horizontalAccuracy)
        ])))
    }

    func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) { finish(.failure(error)) }
}
