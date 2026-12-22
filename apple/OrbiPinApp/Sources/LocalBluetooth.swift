import CoreBluetooth
import Foundation
import OrbiPinCore

/// BLE operations are serialized. The manager is created only after an explicit
/// permission request or a tap with authorization already granted.
@MainActor
final class LocalBluetooth: NSObject, @preconcurrency CBCentralManagerDelegate, @preconcurrency CBPeripheralDelegate {
    static let shared = LocalBluetooth()
    private var central: CBCentralManager?
    private var peripherals: [UUID: CBPeripheral] = [:]
    private var discovered: [String: [UUID: Set<CBUUID>]] = [:]
    private var waiting: CheckedContinuation<JSONValue, Error>?
    private var operation = ""
    private var owner = ""
    private var selected: CBPeripheral?
    private var service: CBUUID?
    private var attribute: CBUUID?
    private var payload = Data()
    private var matches: [UUID: JSONValue] = [:]
    private var timeout: Task<Void, Never>?

    func authorize() {
        if central == nil {
            central = CBCentralManager(delegate: self, queue: .main, options: [CBCentralManagerOptionShowPowerAlertKey: false])
        }
    }

    static func bluetoothID(_ input: String) throws -> CBUUID {
        guard UUID(uuidString: input) != nil ||
                ([4, 8].contains(input.count) && input.allSatisfy(\.isHexDigit)) else {
            throw NativeOperationError.invalid
        }
        return CBUUID(string: input)
    }

    static func bytes(_ hex: String) throws -> Data {
        let bytes = Array(hex.utf8)
        guard !bytes.isEmpty, bytes.count <= 1024, bytes.count.isMultiple(of: 2) else {
            throw NativeOperationError.invalid
        }
        return try Data(stride(from: 0, to: bytes.count, by: 2).map { i in
            guard let value = UInt8(String(decoding: bytes[i...i + 1], as: UTF8.self), radix: 16) else {
                throw NativeOperationError.invalid
            }
            return value
        })
    }

    func perform(_ type: String, _ p: OperationFields, widgetID: String?) async throws -> JSONValue {
        guard waiting == nil, let widgetID, !widgetID.isEmpty else { throw NativeOperationError.invalid }
        authorize()
        guard let central else { throw NativeOperationError.unsupported }
        operation = type
        owner = widgetID
        matches = [:]
        selected = nil
        service = nil
        attribute = nil
        payload = Data()
        if type != "bluetooth.discover" {
            guard let uuid = UUID(uuidString: try p.requiredText("id")),
                  discovered[owner]?[uuid] != nil, let peripheral = peripherals[uuid] else {
                throw NativeOperationError.missing
            }
            selected = peripheral
        }
        if type != "bluetooth.connect" {
            service = try Self.bluetoothID(p.requiredText("service"))
            if let selected, let service {
                guard discovered[owner]?[selected.identifier]?.contains(service) == true else {
                    throw NativeOperationError.missing
                }
                attribute = try Self.bluetoothID(p.requiredText("characteristic"))
            }
        }
        if type == "bluetooth.write" { payload = try Self.bytes(p.requiredText("hex")) }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                waiting = continuation
                timeout = Task {
                    try? await Task.sleep(for: type == "bluetooth.discover" ? .seconds(5) : .seconds(12))
                    guard !Task.isCancelled else { return }
                    if type == "bluetooth.discover", central.state == .poweredOn {
                        self.finish(.success(.array(Array(self.matches.values))))
                    } else {
                        self.finish(.failure(NativeOperationError.timedOut))
                    }
                }
                begin(central)
            }
        } onCancel: { Task { @MainActor in self.finish(.failure(CancellationError())) } }
    }

    private func finish(_ result: Result<JSONValue, Error>) {
        guard let task = waiting else { return }
        waiting = nil
        timeout?.cancel()
        timeout = nil
        if central?.isScanning == true { central?.stopScan() }
        if case .failure = result, let selected { central?.cancelPeripheralConnection(selected) }
        self.selected = nil
        payload = Data()
        task.resume(with: result)
    }

    private func begin(_ central: CBCentralManager) {
        guard waiting != nil, central.state != .unknown else { return }
        guard central.state == .poweredOn else { finish(.failure(NativeOperationError.unsupported)); return }
        if let selected {
            selected.delegate = self
            if selected.state == .connected { ready(selected) }
            else { central.connect(selected) }
        } else if let service { central.scanForPeripherals(withServices: [service]) }
    }

    func centralManagerDidUpdateState(_ central: CBCentralManager) { begin(central) }

    func centralManager(_ central: CBCentralManager, didDiscover peripheral: CBPeripheral,
                        advertisementData: [String: Any], rssi RSSI: NSNumber) {
        guard waiting != nil, operation == "bluetooth.discover", matches.count < 50, let service else { return }
        let id = peripheral.identifier
        peripherals[id] = peripheral
        discovered[owner, default: [:]][id, default: []].insert(service)
        matches[id] = .object(["id": .string(id.uuidString), "name": .string(peripheral.name ?? ""),
                               "rssi": .number(RSSI.doubleValue)])
    }

    func centralManager(_ central: CBCentralManager, didConnect peripheral: CBPeripheral) { ready(peripheral) }
    func centralManager(_ central: CBCentralManager, didFailToConnect peripheral: CBPeripheral, error: Error?) {
        if peripheral == selected { finish(.failure(error ?? NativeOperationError.missing)) }
    }
    func centralManager(_ central: CBCentralManager, didDisconnectPeripheral peripheral: CBPeripheral, error: Error?) {
        if peripheral == selected { finish(.failure(error ?? NativeOperationError.missing)) }
    }

    private func ready(_ peripheral: CBPeripheral) {
        guard peripheral == selected else { return }
        if operation == "bluetooth.connect" { finish(.success(.object(["connected": .bool(true)]))) }
        else if let service { peripheral.discoverServices([service]) }
    }

    func peripheral(_ peripheral: CBPeripheral, didDiscoverServices error: Error?) {
        guard peripheral == selected, let attribute else { return }
        guard error == nil, let target = peripheral.services?.first(where: { $0.uuid == service }) else {
            finish(.failure(error ?? NativeOperationError.missing)); return
        }
        peripheral.discoverCharacteristics([attribute], for: target)
    }

    func peripheral(_ peripheral: CBPeripheral, didDiscoverCharacteristicsFor parent: CBService, error: Error?) {
        guard peripheral == selected, parent.uuid == service else { return }
        guard error == nil, let characteristic = parent.characteristics?.first(where: { $0.uuid == attribute }) else {
            finish(.failure(error ?? NativeOperationError.missing)); return
        }
        if operation == "bluetooth.read", characteristic.properties.contains(.read) {
            peripheral.readValue(for: characteristic)
        } else if operation == "bluetooth.write", characteristic.properties.contains(.write),
                  payload.count <= peripheral.maximumWriteValueLength(for: .withResponse) {
            peripheral.writeValue(payload, for: characteristic, type: .withResponse)
        } else { finish(.failure(NativeOperationError.unsupported)) }
    }

    func peripheral(_ peripheral: CBPeripheral, didUpdateValueFor characteristic: CBCharacteristic, error: Error?) {
        guard peripheral == selected, operation == "bluetooth.read", characteristic.uuid == attribute,
              characteristic.service?.uuid == service else { return }
        guard error == nil, let bytes = characteristic.value else { finish(.failure(error ?? NativeOperationError.missing)); return }
        finish(.success(.object(["hex": .string(bytes.map { String(format: "%02x", $0) }.joined())])))
    }

    func peripheral(_ peripheral: CBPeripheral, didWriteValueFor characteristic: CBCharacteristic, error: Error?) {
        guard peripheral == selected, operation == "bluetooth.write", characteristic.uuid == attribute,
              characteristic.service?.uuid == service else { return }
        if let error { finish(.failure(error)) } else { finish(.success(.object(["written": .bool(true)]))) }
    }
}
