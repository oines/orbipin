import Foundation
import OrbiPinCore
#if ORBIPIN_HEALTH && canImport(HealthKit)
import HealthKit
#endif
#if ORBIPIN_WEATHER && canImport(WeatherKit)
import CoreLocation
import WeatherKit
#endif
#if ORBIPIN_HOME && canImport(HomeKit)
import HomeKit
#endif

/// Each optional feature must be compiled with its matching provisioning
/// profile, entitlements, usage descriptions and privacy declarations.
enum OptionalSystems {
    static func enabled(_ group: String) -> Bool {
        #if ORBIPIN_HEALTH && canImport(HealthKit)
        if group == "health" {
            return HKHealthStore.isHealthDataAvailable()
                && Bundle.main.object(forInfoDictionaryKey: "NSHealthShareUsageDescription") != nil
                && Bundle.main.object(forInfoDictionaryKey: "NSHealthUpdateUsageDescription") != nil
        }
        #endif
        #if ORBIPIN_WEATHER && canImport(WeatherKit)
        if group == "weather" { return true }
        #endif
        #if ORBIPIN_HOME && canImport(HomeKit)
        if group == "home" { return Bundle.main.object(forInfoDictionaryKey: "NSHomeKitUsageDescription") != nil }
        #endif
        return false
    }

    @MainActor static func status(_ key: String) async -> SystemPermission {
        #if ORBIPIN_HEALTH && canImport(HealthKit)
        if key == "health" { return await HealthAccess.status() }
        #endif
        #if ORBIPIN_HOME && canImport(HomeKit)
        if key == "home" { return HomeAccess.shared.status }
        #endif
        return .unavailable
    }

    @MainActor static func request(_ key: String) async throws {
        #if ORBIPIN_HEALTH && canImport(HealthKit)
        if key == "health" { try await HealthAccess.request(); return }
        #endif
        #if ORBIPIN_HOME && canImport(HomeKit)
        if key == "home" { try await HomeAccess.shared.authorize(); return }
        #endif
        throw NativeOperationError.unsupported
    }

    @MainActor static func prepareForTap(_ key: String) async throws {
        #if ORBIPIN_HOME && canImport(HomeKit)
        if key == "home" { try await HomeAccess.shared.restoreForTap() }
        #endif
    }

    @MainActor static func perform(_ type: String, _ p: OperationFields) async throws -> JSONValue {
        #if ORBIPIN_WEATHER && canImport(WeatherKit)
        if type.hasPrefix("weather.") { return try await weather(type, p) }
        #endif
        #if ORBIPIN_HEALTH && canImport(HealthKit)
        if type.hasPrefix("health.") { return try await HealthAccess.perform(type, p) }
        #endif
        #if ORBIPIN_HOME && canImport(HomeKit)
        if type.hasPrefix("home.") { return try await HomeAccess.shared.perform(type, p) }
        #endif
        throw NativeOperationError.unsupported
    }
}

#if ORBIPIN_WEATHER && canImport(WeatherKit)
extension OptionalSystems {
    static func weather(_ type: String, _ p: OperationFields) async throws -> JSONValue {
        let point = try p.coordinate()
        let location = CLLocation(latitude: point.latitude, longitude: point.longitude)
        let service = WeatherService.shared
        let attribution = try await service.attribution
        let payload: JSONValue
        switch type {
        case "weather.current":
            let now = try await service.weather(for: location, including: .current)
            payload = .object([
                "time": .string(ServerDate.string(from: now.date)),
                "temperatureC": .number(now.temperature.converted(to: .celsius).value),
                "symbol": .string(now.symbolName), "condition": .string(now.condition.rawValue),
                "humidity": .number(now.humidity)
            ])
        case "weather.hourly":
            let hours = try p.limit("hours", default: 12, max: 24)
            let forecast = try await service.weather(for: location, including: .hourly)
            payload = .array(forecast.prefix(hours).map { item in
                .object(["time": .string(ServerDate.string(from: item.date)),
                         "temperatureC": .number(item.temperature.converted(to: .celsius).value),
                         "symbol": .string(item.symbolName), "precipitationChance": .number(item.precipitationChance)])
            })
        case "weather.daily":
            let days = try p.limit("days", default: 7, max: 10)
            let forecast = try await service.weather(for: location, including: .daily)
            payload = .array(forecast.prefix(days).map { item in
                .object(["time": .string(ServerDate.string(from: item.date)),
                         "lowC": .number(item.lowTemperature.converted(to: .celsius).value),
                         "highC": .number(item.highTemperature.converted(to: .celsius).value),
                         "symbol": .string(item.symbolName), "precipitationChance": .number(item.precipitationChance)])
            })
        default: throw NativeOperationError.unsupported
        }
        return .object(["data": payload, "attribution": .object([
            "service": .string(attribution.serviceName), "text": .string(attribution.legalAttributionText),
            "url": .string(attribution.legalPageURL.absoluteString),
            "dark": .string(attribution.combinedMarkDarkURL.absoluteString),
            "light": .string(attribution.combinedMarkLightURL.absoluteString)
        ])])
    }
}
#endif

#if ORBIPIN_HEALTH && canImport(HealthKit)
@MainActor
private enum HealthAccess {
    static let store = HKHealthStore()
    static let metrics: [String: (HKQuantityType, HKUnit, String)] = [
        "steps": (HKQuantityType(.stepCount), .count(), "count"),
        "distance": (HKQuantityType(.distanceWalkingRunning), .meter(), "m"),
        "heartRate": (HKQuantityType(.heartRate), .count().unitDivided(by: .minute()), "bpm"),
        "energy": (HKQuantityType(.activeEnergyBurned), .kilocalorie(), "kcal"),
        "water": (HKQuantityType(.dietaryWater), .literUnit(with: .milli), "mL")
    ]
    static let readable = Set<HKObjectType>(metrics.values.map { $0.0 } + [HKWorkoutType.workoutType()])
    static let writable: Set<HKSampleType> = [HKQuantityType(.dietaryWater)]

    static func status() async -> SystemPermission {
        guard HKHealthStore.isHealthDataAvailable() else { return .unavailable }
        // HealthKit never reveals which read types a user has declined.
        let current = try? await store.statusForAuthorizationRequest(toShare: writable, read: readable)
        switch current {
        case .shouldRequest: return .ask
        case .unnecessary: return .healthManaged
        default: return .unavailable
        }
    }

    static func request() async throws {
        try await store.requestAuthorization(toShare: writable, read: readable)
    }

    static func perform(_ type: String, _ p: OperationFields) async throws -> JSONValue {
        if type == "health.water" {
            let water = HKQuantityType(.dietaryWater)
            guard store.authorizationStatus(for: water) == .sharingAuthorized else { throw NativeOperationError.permissions }
            let amount = try p.intValue("milliliters", range: 1...10000)
            let date = try p["at"] == nil ? Date() : p.dateValue("at")
            guard date <= Date() else { throw NativeOperationError.invalid }
            let value = HKQuantity(unit: .literUnit(with: .milli), doubleValue: Double(amount))
            let sample = HKQuantitySample(type: water, quantity: value, start: date, end: date)
            try await store.save(sample)
            return .object(["id": .string(sample.uuid.uuidString)])
        }
        let from = try p.dateValue("from"), to = try p.dateValue("to")
        guard from < to else { throw NativeOperationError.invalid }
        let filter = HKQuery.predicateForSamples(withStart: from, end: to, options: .strictStartDate)
        let limit = try p.limit(default: 50)
        if type == "health.workouts" {
            let query = HKSampleQueryDescriptor(predicates: [.workout(filter)], sortDescriptors: [
                SortDescriptor(\.startDate, order: .reverse)
            ], limit: limit)
            let rows = try await query.result(for: store)
            return .array(rows.map { workout in
                .object(["start": .string(ServerDate.string(from: workout.startDate)),
                         "end": .string(ServerDate.string(from: workout.endDate)),
                         "activity": .number(Double(workout.workoutActivityType.rawValue)),
                         "durationSeconds": .number(workout.duration)])
            })
        }
        let metric = try p.requiredText("metric")
        guard let (quantity, unit, abbreviation) = metrics[metric] else { throw NativeOperationError.invalid }
        let predicate = HKSamplePredicate.quantitySample(type: quantity, predicate: filter)
        if type == "health.statistics" {
            let mean = metric == "heartRate"
            let query = HKStatisticsQueryDescriptor(predicate: predicate, options: mean ? .discreteAverage : .cumulativeSum)
            let stats = try await query.result(for: store)
            let value = mean ? stats?.averageQuantity() : stats?.sumQuantity()
            return .object(["unit": .string(abbreviation), "aggregation": .string(mean ? "average" : "sum"),
                            "value": value.map { .number($0.doubleValue(for: unit)) } ?? .null])
        }
        let query = HKSampleQueryDescriptor(predicates: [predicate], sortDescriptors: [
            SortDescriptor(\.startDate, order: .reverse)
        ], limit: limit)
        let rows = try await query.result(for: store)
        return .array(rows.map { item in
            .object(["start": .string(ServerDate.string(from: item.startDate)),
                     "end": .string(ServerDate.string(from: item.endDate)),
                     "unit": .string(abbreviation), "value": .number(item.quantity.doubleValue(for: unit))])
        })
    }
}
#endif

#if ORBIPIN_HOME && canImport(HomeKit)
@MainActor
private final class HomeAccess: NSObject, @preconcurrency HMHomeManagerDelegate {
    static let shared = HomeAccess()
    private let previouslyStarted = "com.orbipin.home.managerStarted"
    private var manager: HMHomeManager?
    private var ready = false
    private var waiting: CheckedContinuation<Void, Error>?

    var status: SystemPermission {
        guard let flags = manager?.authorizationStatus else { return .ask }
        if flags.contains(.restricted) { return .restricted }
        if flags.contains(.authorized) { return .allowed }
        return flags.contains(.determined) ? .denied : .ask
    }

    // Constructing HMHomeManager can itself ask for access. Only initialize it
    // from a user action, never while building a settings list.
    func restoreForTap() async throws {
        // This flag only avoids asking the user to reopen Settings after
        // relaunch. The manager must verify the actual system authorization.
        if manager == nil, UserDefaults.standard.bool(forKey: previouslyStarted) {
            try await authorize()
        }
    }

    func authorize() async throws {
        if ready, status == .allowed { return }
        guard waiting == nil else { throw NativeOperationError.invalid }
        let timer = Task {
            try await Task.sleep(for: .seconds(30))
            complete(NativeOperationError.timedOut)
        }
        defer { timer.cancel() }
        try await withCheckedThrowingContinuation { continuation in
            waiting = continuation
            ready = false
            manager?.delegate = nil
            manager = HMHomeManager()
            manager?.delegate = self
        }
        UserDefaults.standard.set(true, forKey: previouslyStarted)
    }

    private func complete(_ error: Error?) {
        guard let pending = waiting else { return }
        waiting = nil
        if let error { pending.resume(throwing: error) }
        else { pending.resume() }
    }

    func homeManagerDidUpdateHomes(_ manager: HMHomeManager) {
        guard self.manager === manager else { return }
        ready = true
        if status == .allowed { complete(nil) }
        else if status == .denied || status == .restricted { complete(NativeOperationError.permissions) }
    }

    func homeManager(_ manager: HMHomeManager, didUpdate status: HMHomeManagerAuthorizationStatus) {
        guard self.manager === manager else { return }
        if status.contains(.authorized) {
            if ready { complete(nil) }
        } else if status.contains(.determined) || status.contains(.restricted) {
            complete(NativeOperationError.permissions)
        }
    }

    func perform(_ type: String, _ p: OperationFields) async throws -> JSONValue {
        guard status == .allowed, let manager, ready else { throw NativeOperationError.permissions }
        let accessories = manager.homes.flatMap(\.accessories)
        if type == "home.accessories" {
            return .array(accessories.map { accessory in
                let properties: [JSONValue] = accessory.services.flatMap(\.characteristics).map { item in
                    .object(["id": .string(item.uniqueIdentifier.uuidString),
                             "name": .string(item.localizedDescription),
                             "readable": .bool(item.properties.contains(HMCharacteristicPropertyReadable)),
                             "writable": .bool(item.properties.contains(HMCharacteristicPropertyWritable))])
                }
                return .object(["name": .string(accessory.name), "id": .string(accessory.uniqueIdentifier.uuidString),
                                "characteristics": .array(properties)])
            })
        }
        if type == "home.scenes" {
            return .array(manager.homes.flatMap { home in
                home.actionSets.map { scene -> JSONValue in
                    .object(["home": .string(home.name), "name": .string(scene.name),
                             "id": .string(scene.uniqueIdentifier.uuidString)])
                }
            })
        }
        guard let id = UUID(uuidString: try p.requiredText("id")) else { throw NativeOperationError.invalid }
        if type == "home.run" {
            for home in manager.homes {
                if let scene = home.actionSets.first(where: { $0.uniqueIdentifier == id }) {
                    try await home.executeActionSet(scene)
                    return .bool(true)
                }
            }
            throw NativeOperationError.missing
        }
        guard let item = accessories.flatMap(\.services).flatMap(\.characteristics).first(where: { $0.uniqueIdentifier == id })
        else { throw NativeOperationError.missing }
        if type == "home.read" {
            guard item.properties.contains(HMCharacteristicPropertyReadable) else { throw NativeOperationError.unsupported }
            try await item.readValue()
            if let value = item.value as? NSNumber { return .number(value.doubleValue) }
            if let value = item.value as? String { return .string(value) }
            throw NativeOperationError.unsupported
        }
        guard type == "home.write", item.properties.contains(HMCharacteristicPropertyWritable),
              let number = p.numericValue("value"),
              number >= item.metadata?.minimumValue?.doubleValue ?? -Double.infinity,
              number <= item.metadata?.maximumValue?.doubleValue ?? Double.infinity else { throw NativeOperationError.invalid }
        try await item.writeValue(NSNumber(value: number))
        return .bool(true)
    }
}
#endif
