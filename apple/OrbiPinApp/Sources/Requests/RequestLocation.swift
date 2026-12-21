import CoreLocation
import MapKit
import OrbiPinCore
import SwiftUI

/// Lives only as long as the open request sheet. There is no background
/// location session, and the coordinate stays local until the explicit tap.
@MainActor
final class RequestLocation: NSObject, ObservableObject, @preconcurrency CLLocationManagerDelegate {
    @Published private(set) var fix: CLLocation?
    @Published private(set) var issue: String?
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
        manager.stopUpdatingLocation()
        manager.delegate = nil
        fix = nil
    }

    private func update() {
        guard isActive else { return }
        switch manager.authorizationStatus {
        case .authorizedAlways, .authorizedWhenInUse:
            if manager.accuracyAuthorization != .fullAccuracy {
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
        default: fix = nil; issue = requestText("locationDenied")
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

    var result: JSONValue? {
        guard let point = fix, Self.canShare(point, accuracy: manager.accuracyAuthorization) else { return nil }
        return .object(["latitude": .number(point.coordinate.latitude), "longitude": .number(point.coordinate.longitude),
                        "horizontalAccuracy": .number(point.horizontalAccuracy),
                        "timestamp": .string(ServerDate.string(from: point.timestamp))])
    }
}

struct RequestLocationMap: View {
    @ObservedObject var location: RequestLocation

    var body: some View {
        Group {
            if let point = location.fix {
                let region = MKCoordinateRegion(center: point.coordinate, latitudinalMeters: 425, longitudinalMeters: 425)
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
        .onAppear { location.start() }
        .onDisappear { location.stop() }
    }
}
