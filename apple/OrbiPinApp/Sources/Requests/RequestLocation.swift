import CoreLocation
import MapKit
import OrbiPinCore
import SwiftUI
import UIKit

/// Lives only as long as the open request sheet. There is no background
/// location session, and the coordinate stays local until the explicit tap.
@MainActor
final class RequestLocation: NSObject, ObservableObject, @preconcurrency CLLocationManagerDelegate {
    @Published private(set) var fix: CLLocation?
    @Published private(set) var issue: String?
    @Published private(set) var preparing = false
    @Published private(set) var address: String?
    @Published private(set) var mapImage: UIImage?
    private var place: DeviceRequest.Parameters = [:]
    private var imageData: Data?
    private var preparation: Task<Void, Never>?
    private var timeout: Task<Void, Never>?
    private var snapshotter: MKMapSnapshotter?
    private var cancelAddress: (() -> Void)?
    private let manager = CLLocationManager()
    private var isActive = false
    private var askedForPrecision = false
    private var locating = false

    func start() {
        guard !isActive else { return }
        isActive = true
        issue = nil
        fix = nil
        manager.delegate = self
        manager.desiredAccuracy = kCLLocationAccuracyBest
        if manager.authorizationStatus == .notDetermined {
            manager.requestWhenInUseAuthorization()
        } else {
            update()
        }
    }

    func stop() {
        isActive = false
        locating = false
        resetContext()
        manager.stopUpdatingLocation()
        manager.delegate = nil
        fix = nil
    }

    private func update() {
        guard isActive else { return }
        switch manager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            if manager.accuracyAuthorization != .fullAccuracy {
                resetContext()
                fix = nil
                guard !askedForPrecision else { issue = requestText("precision"); return }
                askedForPrecision = true
                manager.requestTemporaryFullAccuracyAuthorization(withPurposeKey: "ShareOnce") { [weak self] _ in
                    Task { @MainActor in self?.update() }
                }
            } else if !locating && fix == nil {
                locating = true
                issue = nil
                manager.requestLocation()
            }
        case .notDetermined: break
        default: resetContext(); fix = nil; issue = requestText("locationDenied")
        }
    }

    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) { update() }

    func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        guard isActive else { return }
        locating = false
        guard let point = locations.last, Self.canShare(point, accuracy: manager.accuracyAuthorization) else {
            issue = requestText("locationFailed")
            return
        }
        issue = nil
        fix = point
        prepare(point)
    }

    func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        guard isActive else { return }
        locating = false
        issue = requestText("locationFailed")
    }

    static func canShare(_ point: CLLocation, accuracy: CLAccuracyAuthorization, now: Date = .now) -> Bool {
        accuracy == .fullAccuracy && CLLocationCoordinate2DIsValid(point.coordinate)
            && (0...100).contains(point.horizontalAccuracy) && abs(point.timestamp.timeIntervalSince(now)) < 60
    }

    private func resetContext() {
        preparation?.cancel()
        timeout?.cancel()
        snapshotter?.cancel()
        cancelAddress?()
        preparation = nil
        timeout = nil
        snapshotter = nil
        cancelAddress = nil
        preparing = false
        place = [:]
        address = nil
        imageData = nil
        mapImage = nil
    }

    // Origin, address and map are derived from a single immutable location.
    // Missing network data must not prevent a coordinates-only confirmation.
    private func prepare(_ point: CLLocation) {
        resetContext()
        preparing = true
        let options = MKMapSnapshotter.Options()
        options.region = Self.region(for: point)
        options.size = CGSize(width: 480, height: 296)
        options.traitCollection = UITraitCollection(displayScale: 1)
        let renderer = MKMapSnapshotter(options: options)
        snapshotter = renderer
        preparation = Task { [weak self] in
            guard let self else { return }
            async let map = try? renderer.start()
            if let found = await lookup(point), !Task.isCancelled, fix === point {
                place = found
                address = found.textValue("address")
            }
            let snapshot = await map
            guard !Task.isCancelled, fix === point else { return }
            if let snapshot, let data = Self.jpeg(snapshot, for: point),
               let image = UIImage(data: data) {
                imageData = data
                mapImage = image
            }
            preparing = false
            timeout?.cancel()
            snapshotter = nil
            cancelAddress = nil
        }
        timeout = Task { [weak self] in
            do { try await Task.sleep(for: .seconds(6)) } catch { return }
            guard let self, fix === point, preparing else { return }
            preparation?.cancel()
            snapshotter?.cancel()
            cancelAddress?()
            preparing = false
        }
    }

    private func lookup(_ point: CLLocation) async -> DeviceRequest.Parameters? {
        var fields: DeviceRequest.Parameters = [:]
        if #available(iOS 26, *) {
            guard let request = MKReverseGeocodingRequest(location: point) else { return nil }
            cancelAddress = { request.cancel() }
            guard let items = try? await request.mapItems,
                  let address = items.first?.addressRepresentations,
                  let full = address.fullAddress(includingRegion: true, singleLine: true) else { return nil }
            fields["address"] = .string(full)
            if let city = address.cityName { fields["city"] = .string(city) }
            if let country = address.regionName { fields["country"] = .string(country) }
        } else {
            let geocoder = CLGeocoder()
            cancelAddress = { geocoder.cancelGeocode() }
            guard let places = try? await geocoder.reverseGeocodeLocation(point),
                  let first = places.first else { return nil }
            let pieces = [first.name, first.locality, first.administrativeArea, first.country].compactMap { $0 }
            guard !pieces.isEmpty else { return nil }
            fields["address"] = .string(pieces.formatted(.list(type: .and, width: .narrow)))
            if let city = first.locality { fields["city"] = .string(city) }
            if let country = first.country { fields["country"] = .string(country) }
        }
        return fields
    }

    static func region(for point: CLLocation) -> MKCoordinateRegion {
        MKCoordinateRegion(center: point.coordinate, latitudinalMeters: 425, longitudinalMeters: 425)
    }

    private static func jpeg(_ snapshot: MKMapSnapshotter.Snapshot, for location: CLLocation) -> Data? {
        let center = snapshot.point(for: location.coordinate)
        guard center.x.isFinite, center.y.isFinite else { return nil }
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        format.opaque = true
        let image = UIGraphicsImageRenderer(size: snapshot.image.size, format: format).image { _ in
            snapshot.image.draw(at: .zero)
            let dot = UIBezierPath(ovalIn: CGRect(x: center.x - 10, y: center.y - 10, width: 20, height: 20))
            UIColor.systemBlue.setFill()
            dot.fill()
            UIColor.white.setStroke()
            dot.lineWidth = 3
            dot.stroke()
        }
        guard let data = image.jpegData(compressionQuality: 0.8), data.count <= 320 * 1024 else { return nil }
        return data
    }

    static func payload(_ point: CLLocation, place: DeviceRequest.Parameters, image: Data?) -> JSONValue {
        var result: DeviceRequest.Parameters = [
            "latitude": .number(point.coordinate.latitude), "longitude": .number(point.coordinate.longitude),
            "horizontalAccuracy": .number(point.horizontalAccuracy),
            "timestamp": .string(ServerDate.string(from: point.timestamp))
        ]
        if !place.isEmpty { result["placemark"] = .object(place) }
        if let image, image.count <= 320 * 1024,
           let decoded = UIImage(data: image)?.cgImage {
            result["mapSnapshot"] = .object([
                "mimeType": .string("image/jpeg"), "width": .number(Double(decoded.width)),
                "height": .number(Double(decoded.height)), "base64": .string(image.base64EncodedString())
            ])
        }
        return .object(result)
    }

    var result: JSONValue? {
        guard !preparing, let point = fix, Self.canShare(point, accuracy: manager.accuracyAuthorization) else { return nil }
        return Self.payload(point, place: place, image: imageData)
    }
}

struct RequestLocationMap: View {
    @ObservedObject var location: RequestLocation

    var body: some View {
        VStack(spacing: 12) {
            map
            if location.fix != nil {
                if location.preparing {
                    ProgressView(requestText("mapPending")).font(.footnote)
                } else {
                    if let address = location.address {
                        Text(verbatim: address).font(.subheadline)
                    }
                    if let image = location.mapImage {
                        DisclosureGroup(requestText("mapImage")) {
                            Image(uiImage: image).resizable().scaledToFit()
                                .accessibilityLabel(requestText("mapImage"))
                        }
                    }
                    Text(verbatim: requestText(location.address != nil || location.mapImage != nil ? "mapPreview" : "mapOnly"))
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
        .onAppear { location.start() }
        .onDisappear { location.stop() }
    }

    private var map: some View {
        Group {
            if let point = location.fix {
                let region = RequestLocation.region(for: point)
                // Pin the exact sample submitted by the sheet. A live user
                // annotation could move independently while reviewing it.
                Map(initialPosition: .region(region), interactionModes: [.pan, .zoom]) {
                    MapCircle(center: point.coordinate, radius: point.horizontalAccuracy)
                        .foregroundStyle(Color.blue.opacity(0.14))
                        .stroke(Color.blue.opacity(0.4), lineWidth: 1)
                    Annotation(requestText("location.get"), coordinate: point.coordinate) {
                        Circle().fill(Color.blue)
                            .frame(width: 17, height: 17)
                            .overlay(Circle().stroke(.white, lineWidth: 3))
                            .shadow(color: .black.opacity(0.2), radius: 2, y: 1)
                    }
                    .annotationTitles(.hidden)
                }
                .id(point.timestamp)
            } else if let issue = location.issue {
                VStack(spacing: 12) {
                    Text(issue).foregroundStyle(.secondary)
                    if issue != requestText("locationFailed") {
                        Button("device.settings") {
                            if let url = URL(string: UIApplication.openSettingsURLString) {
                                UIApplication.shared.open(url)
                            }
                        }
                    } else {
                        Button("common.refresh") { location.stop(); location.start() }
                    }
                }
                .multilineTextAlignment(.center)
            } else {
                ProgressView()
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: 215)
        .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 18))
        .clipShape(RoundedRectangle(cornerRadius: 18))
    }
}
