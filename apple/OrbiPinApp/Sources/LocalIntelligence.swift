import Foundation
import OrbiPinCore
import Speech
import SwiftUI
import Translation
#if canImport(FoundationModels)
import FoundationModels
#endif

@MainActor
enum LocalIntelligence {
    static func perform(_ type: String, _ p: OperationFields, file: Data? = nil) async throws -> JSONValue {
        switch type {
        case "intelligence.generate":
            #if canImport(FoundationModels)
            if #available(iOS 26, *), SystemLanguageModel.default.isAvailable {
                let prompt = try p.requiredText("prompt")
                guard prompt.utf8.count <= 32_768 else { throw NativeOperationError.tooLarge }
                return .string(try await LanguageModelSession().respond(to: prompt).content)
            }
            #endif
            throw NativeOperationError.unsupported
        case "intelligence.translate":
            guard #available(iOS 18, *) else { throw NativeOperationError.unsupported }
            let source = Locale.Language(identifier: try p.requiredText("source"))
            let target = Locale.Language(identifier: try p.requiredText("target"))
            let text = try p.requiredText("text")
            guard text.utf8.count <= 32_768 else { throw NativeOperationError.tooLarge }
            let available = await LanguageAvailability().status(from: source, to: target)
            guard available != .unsupported else { throw NativeOperationError.unsupported }
            if #available(iOS 26, *), available == .installed {
                let session = TranslationSession(installedSource: source, target: target)
                return .string(try await session.translate(text).targetText)
            }
            let flow = LocalPresentation()
            let view = TranslationPanel(text: text, source: source, target: target, flow: flow)
            let panel = UIHostingController(rootView: view)
            panel.sheetPresentationController?.detents = [.medium()]
            return try await flow.present(panel)
        case "intelligence.transcribe":
            let locale = p.textValue("locale").map { Locale(identifier: $0) } ?? Locale.current
            guard let engine = SFSpeechRecognizer(locale: locale), engine.isAvailable,
                  engine.supportsOnDeviceRecognition else { throw NativeOperationError.unsupported }
            let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".m4a")
            try (file ?? p.boundedData()).write(to: url, options: [.completeFileProtection])
            defer { try? FileManager.default.removeItem(at: url) }
            return try await OnDeviceTranscript().run(engine: engine, url: url)
        default: throw NativeOperationError.unsupported
        }
    }
}

@available(iOS 18, *)
private struct TranslationPanel: View {
    let text: String
    let source: Locale.Language
    let target: Locale.Language
    let flow: LocalPresentation

    var body: some View {
        VStack(spacing: 16) {
            ProgressView()
            Button("common.cancel") { flow.fail() }
        }
        .translationTask(source: source, target: target) { session in
            do {
                let result = try await session.translate(text)
                flow.succeed(.string(result.targetText))
            } catch { flow.fail(error) }
        }
    }
}

@MainActor
private final class OnDeviceTranscript {
    private var waiting: CheckedContinuation<JSONValue, Error>?
    private var task: SFSpeechRecognitionTask?

    func run(engine: SFSpeechRecognizer, url: URL) async throws -> JSONValue {
        let request = SFSpeechURLRecognitionRequest(url: url)
        request.requiresOnDeviceRecognition = true
        request.shouldReportPartialResults = false
        let timeout = Task {
            try await Task.sleep(for: .seconds(45))
            finish(.failure(NativeOperationError.timedOut))
        }
        defer { timeout.cancel(); task?.cancel(); task = nil }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                waiting = continuation
                task = engine.recognitionTask(with: request) { response, error in
                    let text = response?.isFinal == true ? response?.bestTranscription.formattedString : nil
                    Task { @MainActor in
                        if let text { self.finish(.success(.string(text))) }
                        else if let error { self.finish(.failure(error)) }
                    }
                }
            }
        } onCancel: { Task { @MainActor in self.finish(.failure(CancellationError())) } }
    }

    private func finish(_ result: Result<JSONValue, Error>) {
        waiting?.resume(with: result)
        waiting = nil
    }
}
