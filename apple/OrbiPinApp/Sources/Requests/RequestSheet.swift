import OrbiPinCore
import SwiftUI

struct RequestSheet: View {
    let request: DeviceRequest
    @ObservedObject var inbox: RequestInbox
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @StateObject private var location = RequestLocation()
    @State private var operations = NativeOperations()
    @State private var rows: [DeviceRequest.Parameters] = []
    @State private var originals: [DeviceRequest.Parameters] = []
    @State private var selected: Set<Int> = []
    @State private var omitted: Set<String> = []
    @State private var unavailable: [Int: String] = [:]
    @State private var failure: String?
    @State private var loaded = false
    @State private var attempt = 0
    @State private var expanded: Set<Int> = []
    @State private var names: [(id: String, name: String)] = []
    @State private var oversize = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(request.sourceLabel).font(.subheadline.weight(.medium)).foregroundStyle(.secondary)
                Spacer()
                Button { dismiss() } label: {
                    Image(systemName: "xmark.circle.fill").font(.title2)
                        .foregroundStyle(.secondary, Color(.secondarySystemFill))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel(requestText("later"))
                .disabled(inbox.submitting)
            }
            .padding(.leading, 22).padding(.trailing, 12).padding(.top, 12)

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Text(request.isLocation ? requestFormat("shareWith", request.source) : request.action)
                        .font(.title2.bold()).fixedSize(horizontal: false, vertical: true)
                    if !request.reason.isEmpty {
                        Text(request.reason).foregroundStyle(.secondary)
                    }
                    if request.isLocation {
                        RequestLocationMap(location: location)
                    } else if let failure {
                        Text(failure).foregroundStyle(.red)
                        Button("common.refresh") { attempt += 1 }
                        Button("device.settings") {
                            if let url = URL(string: UIApplication.openSettingsURLString) {
                                UIApplication.shared.open(url)
                            }
                        }
                    } else if !loaded {
                        ProgressView().frame(maxWidth: .infinity, minHeight: 120)
                    } else {
                        if request.type == "reminders.list.delete" {
                            Label(requestText("listWarning"), systemImage: "exclamationmark.triangle.fill")
                                .font(.footnote.weight(.medium)).foregroundStyle(.red)
                        }
                        if request.isQuery { scope }
                        if rows.isEmpty { Text(requestText("noResults")).foregroundStyle(.secondary) }
                        if canChoose && rows.count > 1 { chooseAll }
                        ForEach(rows.indices, id: \.self) { i in
                            if i > 0 { Divider() }
                            row(i)
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 22).padding(.bottom, 18)
                .disabled(inbox.submitting)
            }
            .scrollDismissesKeyboard(.interactively)
            footer
        }
        .task(id: attempt) { await load() }
        .onChange(of: selected) { _, _ in oversize = false }
        .onChange(of: omitted) { _, _ in oversize = false }
        .task {
            let delay = max(0, min(request.deadline.timeIntervalSinceNow, 31_536_000))
            try? await Task.sleep(for: .seconds(delay))
            if !Task.isCancelled && !request.isPending { inbox.expire(request) }
        }
        .onChange(of: phase) { _, phase in
            if phase == .background { location.stop() }
            if phase == .active {
                if !request.isPending { inbox.expire(request) }
                else if request.isLocation, location.fix == nil { location.start() }
                inbox.receive()
            }
        }
    }

    private var canChoose: Bool { request.isQuery || request.items != nil }

    private var chooseAll: some View {
        HStack {
            Text(requestFormat("selected", selected.count, rows.count)).foregroundStyle(.secondary)
            Spacer()
            let valid = Set(rows.indices).subtracting(unavailable.keys)
            Button(requestText(selected == valid ? "clearAll" : "selectAll")) {
                selected = selected == valid ? [] : valid
            }
        }.font(.subheadline)
    }

    private var visibleFields: [String] {
        Set(rows.flatMap(\.keys)).subtracting(["id"]).sorted()
    }

    @ViewBuilder private var scope: some View {
        if let input = request.params {
            let range = RequestSummary.list([input.dateText("from"), input.dateText("to"), input.textValue("query"),
                                             input.boolValue("completed").map { requestText($0 ? "completeOnly" : "openOnly") }])
            if !range.isEmpty { Text(range).font(.subheadline.weight(.medium)) }
        }
        if !visibleFields.isEmpty {
            DisclosureGroup {
                ForEach(visibleFields, id: \.self) { field in
                    Toggle(RequestSummary.label(field), isOn: Binding(
                        get: { !omitted.contains(field) },
                        set: { included in
                            if included { omitted.remove(field) } else { omitted.insert(field) }
                        }
                    ))
                }
                if rows.contains(where: { $0["id"] != nil }) {
                    Text(requestText("identifier")).font(.footnote).foregroundStyle(.secondary)
                }
            } label: {
                VStack(alignment: .leading, spacing: 4) {
                    Text(requestFormat("fields", visibleFields.count - omitted.count)).font(.subheadline)
                    Text(visibleFields.filter { !omitted.contains($0) }.map(RequestSummary.label).joined(separator: " · "))
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
    }

    private func row(_ i: Int) -> some View {
        let values = rows[i]
        let original = originals[i]
        let isOpen = expanded.contains(i)
        let markup = values.merging(original) { current, _ in current }
        let fallback = markup.dateText("start") ?? requestFormat("item", i + 1)
        let label = markup.textValue("title") ?? fallback
        let summary = markup.scheduleText
        return VStack(alignment: .leading, spacing: 10) {
            if canChoose {
                HStack(spacing: 10) {
                    Button {
                        if !selected.insert(i).inserted { selected.remove(i) }
                    } label: {
                        HStack(alignment: .center, spacing: 10) {
                            Image(systemName: selected.contains(i) ? "checkmark.circle.fill" : "circle")
                                .font(.title3).foregroundStyle(selected.contains(i) ? AppStyle.brand : Color.secondary)
                            VStack(alignment: .leading, spacing: 5) {
                                Text(label).font(.headline)
                                if !summary.isEmpty { Text(summary).font(.subheadline).foregroundStyle(.secondary) }
                                if let error = unavailable[i] { Text(error).font(.footnote).foregroundStyle(.red) }
                            }
                            Spacer(minLength: 0)
                        }.frame(minHeight: 44).contentShape(Rectangle())
                    }.buttonStyle(.plain).disabled(unavailable[i] != nil)
                        .accessibilityAddTraits(selected.contains(i) ? .isSelected : [])
                    if unavailable[i] == nil {
                        Button {
                            withAnimation { if !expanded.insert(i).inserted { expanded.remove(i) } }
                        } label: {
                            Image(systemName: isOpen ? "chevron.up" : request.isEditor ? "pencil" : "chevron.down")
                                .frame(width: 44, height: 44).contentShape(Rectangle())
                        }.accessibilityLabel(requestText(isOpen ? "collapse" : "details"))
                    }
                }
            }
            if (isOpen || !canChoose) && unavailable[i] == nil {
                if request.isQuery {
                    RequestValues(values: values.filter { !omitted.contains($0.key) })
                } else {
                    RequestParameterView(request: request, input: $rows[i], original: original, destinations: names)
                }
            }
        }
    }

    private var buttonText: String {
        if request.isLocation { return requestText("shareLocation") }
        if request.isQuery { return loaded && rows.isEmpty ? requestText("shareEmpty") : requestFormat("share", selected.count) }
        if request.items != nil { return request.batchLabel(selected.count) }
        if request.type == "reminder.complete" {
            return requestText(rows.first?.boolValue("completed") == false ? "reopen" : "reminder.complete")
        }
        return request.action
    }

    private var disabled: Bool {
        if inbox.submitting || !request.isPending || oversize { return true }
        if request.isLocation { return location.fix == nil || location.preparing }
        if !loaded || failure != nil { return true }
        if request.isQuery && rows.isEmpty { return false }
        if !visibleFields.isEmpty && visibleFields.count == omitted.count { return true }
        return selected.isEmpty
    }

    private var footer: some View {
        VStack(spacing: 6) {
            if let problem = inbox.problem { Text(problem).font(.footnote).foregroundStyle(.red) }
            if oversize {
                Text(requestText("tooLarge")).font(.footnote).foregroundStyle(.red)
            } else if request.isQuery && !request.isLocation {
                Text(requestText(request.sourceType == "program" ? "programShare" : "agentShare"))
                    .font(.footnote).foregroundStyle(.secondary)
            }
            Button {
                confirm()
            } label: {
                Group {
                    if inbox.submitting { ProgressView() } else { Text(buttonText).fontWeight(.semibold) }
                }
                .frame(maxWidth: .infinity).frame(minHeight: 26)
            }
            .buttonStyle(.borderedProminent).controlSize(.large)
            .tint(request.isDestructive ? .red : AppStyle.brand)
            .disabled(disabled)
            Button(role: .destructive) { Task { await inbox.reject(request) } } label: {
                Text(requestText("reject")).frame(minHeight: 40)
            }
            .disabled(inbox.submitting)
        }
        .padding(.horizontal, 22).padding(.top, 10).padding(.bottom, 8)
    }

    private func confirm() {
        guard !disabled else { return }
        let selection: RequestSubmission.Selection
        let success: String
        if request.isLocation {
            guard let result = location.result else {
                location.stop()
                location.start()
                inbox.problem = requestText("locationRefresh")
                return
            }
            guard RequestSubmission.fits(result) else { oversize = true; return }
            selection = .read(result)
            success = requestFormat("sharedLocation", request.source)
        } else if request.isQuery {
            let data = RequestSubmission.sharedRows(rows, selected: selected, omitted: omitted)
            guard RequestSubmission.fits(data) else { oversize = true; return }
            selection = .read(data)
            success = requestFormat("shared", request.source, selected.count)
        } else {
            selection = .write(rows, selected)
            success = requestFormat("done", buttonText)
        }
        let submission = RequestSubmission(request: request, selection: selection)
        Task { await inbox.confirm(submission, using: operations, success: success) }
    }

    private func load() async {
        guard !request.isLocation else { return }
        loaded = false
        rows = []
        originals = []
        unavailable = [:]
        selected = []
        failure = nil
        do {
            if request.isQuery {
                let value = try await operations.preview(type: request.type, params: request.params ?? [:])
                guard case .array(let items) = value else { throw NativeOperationError.invalid }
                rows = try items.map {
                    guard case .object(let item) = $0 else { throw NativeOperationError.invalid }
                    return item
                }
                originals = Array(repeating: [:], count: rows.count)
            } else {
                for (i, input) in request.inputs.enumerated() {
                    try Task.checkCancellation()
                    var original: DeviceRequest.Parameters = [:]
                    do {
                        if case .object(let item) = try await operations.preview(type: request.type, params: input) {
                            original = item
                        }
                    } catch {
                        guard request.items != nil, error as? NativeOperationError != .permissions else { throw error }
                        unavailable[i] = error.localizedDescription
                    }
                    originals.append(original)
                    var draft = input
                    if request.type.hasSuffix(".create") {
                        for key in ["calendarId", "listId"] where draft[key] == nil { draft[key] = original[key] }
                    }
                    rows.append(draft)
                }
                names = operations.destinations(type: request.type)
            }
            selected = Set(rows.indices).subtracting(unavailable.keys)
            loaded = true
        } catch is CancellationError {
        } catch {
            failure = error.localizedDescription
        }
    }
}
