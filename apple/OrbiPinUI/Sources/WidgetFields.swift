import OrbiPinCore
import SwiftUI
#if !ORBIPIN_OFFLINE_RENDERER
import MapKit
#endif

/// App detail fields emit the same named actions as a widget button. Nothing
/// in the renderer requests permissions, picks a photo, or writes app state.
struct WidgetFields: View {
    let node: [String: JSONValue]
    let send: (String, [String: String]) -> Void
    @Environment(\.orbiPreview) private var preview
    @Environment(\.self) private var environment
    @Environment(\.dynamicTypeSize) private var typeSize
    @FocusState private var focused: Bool
    @State private var draft: String?
    @State private var sliderValue: Double?

    private var type: String { node["type"]?.fieldText ?? "" }
    private var label: String { node["label"]?.fieldText ?? node["title"]?.fieldText ?? "" }
    private var value: String { node["value"]?.fieldText ?? "" }
    private var action: String { node["actionId"]?.fieldText ?? "" }
    private var editable: Bool { !preview && environment.isEnabled && !action.isEmpty }

    var body: some View {
        if type == "map" {
            map
        } else {
            #if ORBIPIN_OFFLINE_RENDERER
            snapshot
            #else
            if preview {
                snapshot
            } else {
                control
                    .disabled(!editable)
            }
            #endif
        }
    }

    // Read-only previews and the offline renderer avoid AppKit-backed fields.
    private var snapshot: some View {
        HStack {
            Text(verbatim: label)
            Spacer(minLength: 4)
            if type == "imagepicker" {
                Image(systemName: "photo")
            } else if type == "securefield" {
                Text(verbatim: value.isEmpty ? "" : "••••••")
            } else {
                Text(verbatim: choices.first(where: { $0.value == value })?.label ?? value)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(10)
        .background(.quaternary, in: RoundedRectangle(cornerRadius: 10))
    }

    @ViewBuilder private var control: some View {
        switch type {
        case "textfield", "texteditor", "securefield", "numberfield":
            input
        case "stepper":
            Stepper(value: numberBinding, in: bounds, step: step) {
                LabeledContent(label, value: numberBinding.wrappedValue.formatted())
            }
        case "slider":
            slider
        case "picker", "segmentedcontrol":
            picker
        case "datepicker", "calendar":
            datePicker
        case "colorpicker":
            ColorPicker(label, selection: colorBinding, supportsOpacity: value.hasRGBA)
        case "imagepicker":
            Button { emit() } label: { Label(label, systemImage: "photo") }
        default:
            EmptyView()
        }
    }

    private func emit(_ newValue: String? = nil) {
        guard editable else { return }
        var fields: [String: String] = [:]
        if case .object(let params) = node["params"] {
            fields = params.compactMapValues(\.fieldText)
        }
        if let newValue { fields["value"] = newValue }
        send(action, fields)
    }

    private var text: Binding<String> {
        Binding(get: { draft ?? value }, set: { draft = $0 })
    }

    private var input: some View {
        let prompt = Text(verbatim: node["placeholder"]?.fieldText ?? label)
        return HStack(alignment: .top, spacing: 6) {
            Group {
                switch type {
                case "texteditor":
                    VStack(alignment: .leading, spacing: 6) {
                        if !label.isEmpty { Text(verbatim: label).font(.subheadline) }
                        TextEditor(text: text).frame(minHeight: 88)
                            .scrollContentBackground(.hidden)
                            .background(.quaternary, in: RoundedRectangle(cornerRadius: 10))
                            .accessibilityLabel(label)
                    }
                case "securefield":
                    SecureField(label, text: text, prompt: prompt)
                case "numberfield":
                    TextField(label, text: text, prompt: prompt)
                        #if os(iOS)
                        .keyboardType(.numbersAndPunctuation)
                        #endif
                default:
                    TextField(label, text: text, prompt: prompt)
                }
            }
            .textFieldStyle(.roundedBorder)
            .focused($focused)
            .onSubmit { focused = false }
            .onChange(of: focused) { wasFocused, isFocused in
                if wasFocused && !isFocused { commitText() }
            }
            if focused {
                Button { focused = false } label: {
                    Image(systemName: "checkmark.circle.fill").font(.title3).frame(minWidth: 44, minHeight: 44)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("common.done"))
            }
        }
    }

    private func commitText() {
        guard let draft else { return }
        self.draft = nil
        guard draft != value else { return }
        if type == "numberfield", !draft.isEmpty {
            let normalized = draft.replacingOccurrences(of: environment.locale.decimalSeparator ?? ".", with: ".")
            guard var n = Double(normalized), n.isFinite else { return }
            if let lower = node["min"]?.fieldNumber { n = max(lower, n) }
            if let upper = node["max"]?.fieldNumber { n = min(upper, n) }
            emit(fieldNumberText(n))
        } else {
            emit(draft)
        }
    }

    private var bounds: ClosedRange<Double> {
        let lower = node["min"]?.fieldNumber ?? 0
        let upper = node["max"]?.fieldNumber ?? 100
        guard upper > lower, (upper - lower).isFinite else { return 0...100 }
        return lower...upper
    }

    private var step: Double {
        let n = node["step"]?.fieldNumber ?? 1
        return n > 0 ? min(n, bounds.upperBound - bounds.lowerBound) : 1
    }

    private var numberBinding: Binding<Double> {
        Binding(get: {
            let v = sliderValue ?? node["value"]?.fieldNumber ?? bounds.lowerBound
            return min(bounds.upperBound, max(bounds.lowerBound, v))
        }, set: { v in
            if type == "slider" { sliderValue = v }
            else { emit(fieldNumberText(v)) }
        })
    }

    private var slider: some View {
        VStack(alignment: .leading) {
            LabeledContent(label, value: numberBinding.wrappedValue.formatted(.number.precision(.fractionLength(0...3))))
            Slider(value: numberBinding, in: bounds, onEditingChanged: { active in
                guard !active, var v = sliderValue else { return }
                sliderValue = nil
                if let unit = node["step"]?.fieldNumber, unit > 0 {
                    let steps = ((v - bounds.lowerBound) / unit).rounded()
                    if steps.isFinite {
                        v = min(bounds.upperBound, max(bounds.lowerBound, bounds.lowerBound + steps * unit))
                    }
                }
                emit(fieldNumberText(v))
            })
            .accessibilityLabel(label)
        }
    }

    private struct Choice {
        let label: String
        let value: String
    }

    private var choices: [Choice] {
        guard case .array(let options) = node["options"] else { return [] }
        var ids = Set<String>()
        return options.compactMap { option in
            let title: String?
            let key: String?
            if case .object(let item) = option {
                title = item["label"]?.fieldText ?? item["title"]?.fieldText
                key = item["value"]?.fieldText ?? item["id"]?.fieldText ?? title
            } else {
                title = option.fieldText
                key = title
            }
            guard let key, ids.insert(key).inserted else { return nil }
            return Choice(label: title ?? key, value: key)
        }
    }

    @ViewBuilder private var picker: some View {
        let options = choices
        if options.isEmpty {
            Text(verbatim: label).foregroundStyle(.secondary)
        } else {
            let selected = options.contains { $0.value == value } ? value : options[0].value
            let control = Picker(label, selection: Binding(get: { selected }, set: { emit($0) })) {
                ForEach(options, id: \.value) { option in
                    Text(verbatim: option.label).tag(option.value)
                }
            }
            if type == "segmentedcontrol" && !typeSize.isAccessibilitySize {
                control.pickerStyle(.segmented)
            } else {
                control.pickerStyle(.menu)
            }
        }
    }

    @ViewBuilder private var datePicker: some View {
        let dayOnly = type == "calendar" || value.count == 10
        let format = dayFormat
        let selection = Binding<Date>(get: {
            ServerDate.parse(value) ?? format.date(from: value) ?? .now
        }, set: { date in
            emit(dayOnly ? format.string(from: date) : ServerDate.string(from: date))
        })
        if type == "calendar" {
            DatePicker(label, selection: selection, displayedComponents: .date).datePickerStyle(.graphical)
        } else {
            DatePicker(label, selection: selection, displayedComponents: dayOnly ? [.date] : [.date, .hourAndMinute])
        }
    }

    private var dayFormat: DateFormatter {
        let format = DateFormatter()
        format.locale = Locale(identifier: "en_US_POSIX")
        format.calendar = Calendar(identifier: .gregorian)
        format.timeZone = environment.timeZone
        format.dateFormat = "yyyy-MM-dd"
        return format
    }

    private var colorBinding: Binding<Color> {
        Binding(get: { value.fieldColor ?? .accentColor }, set: { color in
            let resolved = color.resolve(in: environment)
            var components = [resolved.red, resolved.green, resolved.blue]
            if value.hasRGBA { components.append(resolved.opacity) }
            let hex = components.map { String(format: "%02X", Int((min(1, max(0, $0)) * 255).rounded())) }
            emit("#" + hex.joined())
        })
    }

    @ViewBuilder private var map: some View {
        if let latitude = node["latitude"]?.fieldNumber,
           let longitude = node["longitude"]?.fieldNumber,
           (-90...90).contains(latitude), (-180...180).contains(longitude) {
            #if ORBIPIN_OFFLINE_RENDERER
            mapSummary(latitude, longitude)
            #else
            if preview || !environment.isEnabled {
                mapSummary(latitude, longitude)
            } else {
                let point = CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
                let region = MKCoordinateRegion(center: point, latitudinalMeters: 800, longitudinalMeters: 800)
                Map(initialPosition: .region(region), interactionModes: [.pan, .zoom]) {
                    Marker(label, coordinate: point)
                }
                .id([latitude, longitude])
                .frame(minHeight: 190)
                .clipShape(RoundedRectangle(cornerRadius: 16))
            }
            #endif
        } else {
            Label(label, systemImage: "map").foregroundStyle(.secondary)
        }
    }

    private func mapSummary(_ latitude: Double, _ longitude: Double) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(label, systemImage: "mappin.and.ellipse")
            Text(verbatim: String(format: "%.5f, %.5f", latitude, longitude))
                .font(.callout.monospacedDigit()).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, minHeight: 120)
        .background(.quaternary, in: RoundedRectangle(cornerRadius: 16))
    }
}

private func fieldNumberText(_ n: Double) -> String {
    if let integer = Int(exactly: n) { return String(integer) }
    return String(n)
}

private extension JSONValue {
    var fieldText: String? {
        switch self {
        case .string(let s): s
        case .number(let n): fieldNumberText(n)
        case .bool(let flag): String(flag)
        default: nil
        }
    }

    var fieldNumber: Double? {
        guard let text = fieldText, let n = Double(text), n.isFinite else { return nil }
        return n
    }
}

private extension String {
    var hasRGBA: Bool { count == (hasPrefix("#") ? 9 : 8) }

    var fieldColor: Color? {
        let hex = hasPrefix("#") ? String(dropFirst()) : self
        guard hex.count == 6 || hex.count == 8, let n = UInt32(hex, radix: 16) else { return nil }
        let rgb = hex.count == 8 ? n >> 8 : n
        return Color(red: Double((rgb >> 16) & 255) / 255, green: Double((rgb >> 8) & 255) / 255,
                     blue: Double(rgb & 255) / 255, opacity: hex.count == 8 ? Double(n & 255) / 255 : 1)
    }
}
