import CoreImage
import CoreImage.CIFilterBuiltins
import Foundation
import ImageIO
import MediaPlayer
import OrbiPinCore
import Vision

enum LocalMedia {
    @MainActor static func music(_ type: String, _ p: OperationFields) throws -> JSONValue {
        #if targetEnvironment(simulator)
        throw NativeOperationError.unsupported
        #else
        let player = MPMusicPlayerController.systemMusicPlayer
        func details(_ item: MPMediaItem) -> JSONValue {
            var fields: OperationFields = ["id": .string(String(item.persistentID)), "duration": .number(item.playbackDuration)]
            if let title = item.title { fields["title"] = .string(title) }
            if let artist = item.artist { fields["artist"] = .string(artist) }
            if let album = item.albumTitle { fields["album"] = .string(album) }
            return .object(fields)
        }
        switch type {
        case "music.search":
            let query = try p.requiredText("query")
            let limit = try p.limit()
            let matches = (MPMediaQuery.songs().items ?? []).lazy.filter { item in
                [item.title, item.albumTitle, item.artist].contains { $0?.localizedCaseInsensitiveContains(query) == true }
            }.prefix(limit)
            return .array(matches.map(details))
        case "music.current":
            return .object(["track": player.nowPlayingItem.map(details) ?? .null,
                            "playing": .bool(player.playbackState == .playing)])
        case "music.play":
            if let id = p.textValue("id") {
                guard let persistentID = UInt64(id) else { throw NativeOperationError.invalid }
                let query = MPMediaQuery.songs()
                query.addFilterPredicate(MPMediaPropertyPredicate(value: NSNumber(value: persistentID),
                                                                  forProperty: MPMediaItemPropertyPersistentID))
                guard let track = query.items?.first else { throw NativeOperationError.missing }
                player.setQueue(with: MPMediaItemCollection(items: [track]))
            } else if player.nowPlayingItem == nil { throw NativeOperationError.missing }
            player.play()
        case "music.pause": player.pause()
        case "music.skip":
            switch p.textValue("direction") ?? "next" {
            case "previous": player.skipToPreviousItem()
            case "next": player.skipToNextItem()
            default: throw NativeOperationError.invalid
            }
        default: throw NativeOperationError.unsupported
        }
        return .object(["requested": .bool(true)])
        #endif
    }

    // Bound decoding as well as input size. A small compressed file can have
    // dimensions far larger than an app intent's memory budget.
    static func vision(_ type: String, _ p: OperationFields, owner: String? = nil, file: Data? = nil) async throws -> JSONValue {
        try Task.checkCancellation()
        if type == "vision.qr" {
            let text = try p.requiredText("text")
            guard text.utf8.count <= 2048 else { throw NativeOperationError.tooLarge }
            let code = CIFilter.qrCodeGenerator()
            code.message = Data(text.utf8)
            guard let image = code.outputImage else { throw NativeOperationError.invalid }
            let quiet = image.extent.insetBy(dx: -4, dy: -4)
            let output = image.composited(over: CIImage(color: .white).cropped(to: quiet))
                .transformed(by: CGAffineTransform(scaleX: 4, y: 4))
            guard let png = CIContext().pngRepresentation(of: output, format: .RGBA8,
                                                         colorSpace: CGColorSpaceCreateDeviceRGB()) else {
                throw NativeOperationError.save
            }
            return try await LocalAttachments.save(png, owner: owner, mime: "image/png")
        }
        let options: [CFString: Any] = [kCGImageSourceCreateThumbnailFromImageAlways: true,
                                      kCGImageSourceCreateThumbnailWithTransform: true,
                                      kCGImageSourceThumbnailMaxPixelSize: 2048]
        guard let source = CGImageSourceCreateWithData(try (file ?? p.boundedData()) as CFData, nil),
              let image = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary) else {
            throw NativeOperationError.invalid
        }
        let handler = VNImageRequestHandler(cgImage: image)
        switch type {
        case "vision.ocr":
            let request = VNRecognizeTextRequest()
            request.automaticallyDetectsLanguage = true
            try handler.perform([request])
            let lines = (request.results ?? []).prefix(256).compactMap { $0.topCandidates(1).first?.string }
            return .string(lines.joined(separator: "\n"))
        case "vision.scan":
            let request = VNDetectBarcodesRequest()
            try handler.perform([request])
            return .array((request.results ?? []).prefix(64).compactMap { item in
                guard let text = item.payloadStringValue else { return nil }
                return .object(["text": .string(text), "symbology": .string(item.symbology.rawValue)])
            })
        default: throw NativeOperationError.unsupported
        }
    }
}
