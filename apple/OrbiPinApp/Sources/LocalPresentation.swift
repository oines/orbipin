import ContactsUI
import MessageUI
import OrbiPinCore
import PhotosUI
import UIKit
import UniformTypeIdentifiers

/// A fresh delegate per foreground action. No controller or picked content
/// survives dismissal. Selection and sending always stay with the user.
@MainActor
final class LocalPresentation: NSObject, PHPickerViewControllerDelegate, UINavigationControllerDelegate,
    UIImagePickerControllerDelegate, UIDocumentPickerDelegate, @preconcurrency CNContactPickerDelegate,
    @preconcurrency MFMailComposeViewControllerDelegate, @preconcurrency MFMessageComposeViewControllerDelegate,
    UIAdaptivePresentationControllerDelegate {

    private var pending: CheckedContinuation<JSONValue, Error>?
    private weak var controller: UIViewController?
    private var importing = false
    private var owner: String?

    static func presenter() throws -> UIViewController {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            .filter { $0.activationState == .foregroundActive }
        guard scenes.count == 1, let root = scenes.first?.keyWindow?.rootViewController,
              root.presentedViewController == nil, root.viewIfLoaded?.window != nil else {
            throw NativeOperationError.foreground
        }
        return root
    }

    static func perform(_ type: String, _ p: OperationFields, owner: String? = nil, file: Data? = nil) async throws -> JSONValue {
        let flow = LocalPresentation()
        flow.owner = owner
        let controller: UIViewController
        var directory: URL?
        defer {
            if let directory { try? FileManager.default.removeItem(at: directory) }
            withExtendedLifetime(flow) {}
        }
        switch type {
        case "photos.pick":
            var config = PHPickerConfiguration()
            config.filter = .images
            config.selectionLimit = 1
            let picker = PHPickerViewController(configuration: config)
            picker.delegate = flow
            controller = picker
        case "camera.capture":
            guard UIImagePickerController.isSourceTypeAvailable(.camera) else { throw NativeOperationError.unsupported }
            let picker = UIImagePickerController()
            picker.sourceType = .camera
            picker.delegate = flow
            controller = picker
        case "files.pick", "files.export":
            let picker: UIDocumentPickerViewController
            if type == "files.pick" {
                flow.importing = true
                picker = UIDocumentPickerViewController(forOpeningContentTypes: [.data], asCopy: true)
            } else {
                let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
                let name = try exportName(p)
                let data = try file ?? p.boundedData()
                try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false)
                directory = url
                let destination = url.appendingPathComponent(name, isDirectory: false)
                try data.write(to: destination, options: [.completeFileProtection])
                picker = UIDocumentPickerViewController(forExporting: [destination], asCopy: true)
            }
            picker.delegate = flow
            controller = picker
        case "share.present":
            let items: [Any]
            if let file {
                guard p["text"] == nil else { throw NativeOperationError.invalid }
                items = [file]
            } else { items = [try p.requiredText("text")] }
            let sheet = UIActivityViewController(activityItems: items, applicationActivities: nil)
            sheet.completionWithItemsHandler = { _, shared, _, error in
                if let error { flow.fail(error) } else { flow.succeed(.object(["completed": .bool(shared)])) }
            }
            controller = sheet
        case "contacts.pick":
            let picker = CNContactPickerViewController()
            picker.displayedPropertyKeys = [CNContactGivenNameKey, CNContactFamilyNameKey, CNContactPhoneNumbersKey, CNContactEmailAddressesKey]
            picker.delegate = flow
            controller = picker
        case "phone.dial":
            let number = try p.requiredText("number")
            guard number.utf8.count <= 40, number.allSatisfy({ "0123456789+ -()".contains($0) }),
                  let url = URL(string: "tel:" + number.filter { "0123456789+".contains($0) }) else {
                throw NativeOperationError.invalid
            }
            guard await UIApplication.shared.open(url) else { throw NativeOperationError.unsupported }
            return .object(["opened": .bool(true)])
        case "messages.compose":
            guard MFMessageComposeViewController.canSendText() else { throw NativeOperationError.unsupported }
            let compose = MFMessageComposeViewController()
            compose.recipients = try p.strings("recipients")
            compose.body = try p.requiredText("text")
            compose.messageComposeDelegate = flow
            controller = compose
        case "mail.compose":
            guard MFMailComposeViewController.canSendMail() else { throw NativeOperationError.unsupported }
            let compose = MFMailComposeViewController()
            compose.setToRecipients(try p.strings("recipients"))
            compose.setSubject(try p.requiredText("subject"))
            compose.setMessageBody(try p.requiredText("text"), isHTML: false)
            compose.mailComposeDelegate = flow
            controller = compose
        case "clipboard.paste":
            let paste = TextPasteController()
            paste.received = { text in
                guard let text else { flow.fail(NativeOperationError.missing); return }
                guard text.utf8.count <= 40 * 1024 else { flow.fail(NativeOperationError.tooLarge); return }
                flow.succeed(.string(text))
            }
            controller = paste
        default: throw NativeOperationError.unsupported
        }
        return try await flow.present(controller)
    }

    static func exportName(_ input: OperationFields) throws -> String {
        let name = try input.requiredText("filename")
        guard !name.hasPrefix("."), name.utf8.count <= 200,
              name.rangeOfCharacter(from: CharacterSet(charactersIn: "/\\:").union(.controlCharacters)) == nil else {
            throw NativeOperationError.invalid
        }
        return name
    }

    func present(_ child: UIViewController) async throws -> JSONValue {
        let host = try Self.presenter()
        self.controller = child
        if let popover = child.popoverPresentationController {
            popover.sourceView = host.view
            popover.sourceRect = CGRect(x: host.view.bounds.midX, y: host.view.bounds.midY, width: 1, height: 1)
            popover.permittedArrowDirections = []
        }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                pending = continuation
                host.present(child, animated: true)
                child.presentationController?.delegate = self
            }
        } onCancel: { Task { @MainActor in self.fail(CancellationError()) } }
    }

    private func finish(_ result: Result<JSONValue, Error>) {
        guard let continuation = pending else { return }
        pending = nil
        guard let controller, controller.presentingViewController != nil, !controller.isBeingDismissed else {
            continuation.resume(with: result)
            return
        }
        controller.dismiss(animated: true) { continuation.resume(with: result) }
    }

    func succeed(_ value: JSONValue) { finish(.success(value)) }
    func fail(_ error: Error = NativeOperationError.cancelled) { finish(.failure(error)) }

    func presentationControllerDidDismiss(_ presentationController: UIPresentationController) { fail() }

    func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
        guard let source = results.first?.itemProvider, source.canLoadObject(ofClass: UIImage.self) else { fail(); return }
        source.loadObject(ofClass: UIImage.self) { value, _ in
            let image = value as? UIImage
            Task { @MainActor in self.returnImage(image) }
        }
    }

    func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
        returnImage(info[.originalImage] as? UIImage)
    }

    func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { fail() }

    private func returnImage(_ image: UIImage?) {
        guard let image else { fail(NativeOperationError.missing); return }
        let ratio = min(1, 1536 / max(image.size.height, image.size.width))
        let size = CGSize(width: image.size.width * ratio, height: image.size.height * ratio)
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let data = UIGraphicsImageRenderer(size: size, format: format).jpegData(withCompressionQuality: 0.8) { _ in
            image.draw(in: CGRect(origin: .zero, size: size))
        }
        guard data.count <= 2_097_152 else { fail(NativeOperationError.tooLarge); return }
        do { succeed(try LocalAttachments.save(data, owner: owner, mime: "image/jpeg")) }
        catch { fail(error) }
    }

    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) { fail() }

    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        guard let url = urls.first else { fail(); return }
        guard importing else { succeed(.object(["exported": .bool(true)])); return }
        defer { try? FileManager.default.removeItem(at: url) }
        do {
            let file = try FileHandle(forReadingFrom: url)
            defer { try? file.close() }
            let data = try file.read(upToCount: 2_097_153) ?? Data()
            guard data.count <= 2_097_152 else { throw NativeOperationError.tooLarge }
            succeed(try LocalAttachments.save(data, owner: owner, filename: url.lastPathComponent))
        } catch { fail(error) }
    }

    func contactPickerDidCancel(_ picker: CNContactPickerViewController) { fail() }
    func contactPicker(_ picker: CNContactPickerViewController, didSelect person: CNContact) {
        let fields = [CNContactGivenNameKey, CNContactFamilyNameKey, CNContactPhoneNumbersKey, CNContactEmailAddressesKey]
        guard fields.allSatisfy(person.isKeyAvailable) else { fail(NativeOperationError.missing); return }
        let name = [person.givenName, person.familyName].filter { !$0.isEmpty }.joined(separator: " ")
        succeed(.object(["name": .string(name),
                         "phones": .array(person.phoneNumbers.map { .string($0.value.stringValue) }),
                         "emails": .array(person.emailAddresses.map { .string($0.value as String) })]))
    }

    func mailComposeController(_ controller: MFMailComposeViewController, didFinishWith result: MFMailComposeResult, error: Error?) {
        if let error { fail(error) }
        else { succeed(.object(["sent": .bool(result == .sent), "saved": .bool(result == .saved)])) }
    }

    func messageComposeViewController(_ controller: MFMessageComposeViewController, didFinishWith result: MessageComposeResult) {
        succeed(.object(["sent": .bool(result == .sent)]))
    }
}

@MainActor
private final class TextPasteController: UIViewController {
    var received: ((String?) -> Void)?

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .systemBackground
        sheetPresentationController?.detents = [.medium()]
        sheetPresentationController?.prefersGrabberVisible = true
        pasteConfiguration = UIPasteConfiguration(acceptableTypeIdentifiers: [UTType.plainText.identifier])
        let control = UIPasteControl(configuration: .init())
        control.target = self
        let caption = UILabel()
        caption.font = .preferredFont(forTextStyle: .headline)
        caption.text = nativeString("paste")
        let cancel = UIButton(type: .system, primaryAction: UIAction(title: String(localized: "common.cancel")) { [weak self] _ in
            self?.received?(nil)
        })
        let stack = UIStackView(arrangedSubviews: [caption, control, cancel])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 20
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: view.centerYAnchor)
        ])
    }

    override func paste(itemProviders: [NSItemProvider]) {
        guard let provider = itemProviders.first else { received?(nil); return }
        provider.loadObject(ofClass: NSString.self) { value, _ in
            let text = value as? String
            Task { @MainActor in self.received?(text) }
        }
    }
}

/// Short-lived, process-local references avoid passing multi-megabyte images
/// through the JS heap. A reference cannot be resolved by another widget.
@MainActor
enum LocalAttachments {
    private struct Attachment {
        let owner: String
        let data: Data
        let expires: ContinuousClock.Instant
    }

    private static var entries: [String: Attachment] = [:]

    static func save(_ data: Data, owner: String?, mime: String? = nil, filename: String? = nil) throws -> JSONValue {
        guard data.count <= 2_097_152 else { throw NativeOperationError.tooLarge }
        var result: OperationFields = ["size": .number(Double(data.count))]
        if let filename { result["filename"] = .string(filename) }
        if let mime { result["mimeType"] = .string(mime) }
        if data.count <= 40 * 1024 { result["base64"] = .string(data.base64EncodedString()) }
        if let owner, !owner.isEmpty {
            let id = UUID().uuidString
            if entries.count >= 8, let oldest = entries.min(by: { $0.value.expires < $1.value.expires }) {
                entries[oldest.key] = nil
            }
            entries[id] = Attachment(owner: owner, data: data, expires: .now + .seconds(120))
            result["reference"] = .string(id)
            Task {
                try await Task.sleep(for: .seconds(120))
                entries[id] = nil
            }
        } else if result["base64"] == nil { throw NativeOperationError.tooLarge }
        return .object(result)
    }

    static func lookup(_ p: OperationFields, widgetID: String?) throws -> Data? {
        guard let id = p.textValue("reference") else { return nil }
        guard p["base64"] == nil else { throw NativeOperationError.invalid }
        guard let item = entries[id], item.owner == widgetID, item.expires > .now else { throw NativeOperationError.missing }
        return item.data
    }
}
