// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "OrbiPinPreview",
    platforms: [.macOS(.v14)],
    products: [.executable(name: "orbipin-render", targets: ["OrbiPinRender"])],
    targets: [
        // This tool has no client, account, image cache or credentials module.
        .target(
            name: "OrbiPinCore", path: "OrbiPinCore/Sources",
            exclude: [
                "ActivityAttributes.swift", "ActivityRegistrations.swift", "AppleAccount.swift",
                "AutomationClient.swift", "CredentialKeychain.swift", "DeviceRequests.swift", "DeviceSession.swift",
                "ImageCache.swift", "ManagementClient.swift", "ManagementModels.swift",
                "OrbiPinActionRunner.swift", "OrbiPinClient.swift", "OrbiPinError.swift",
                "OrbiPinWebSocket.swift", "ScheduleDescription.swift", "ServerMessage.swift",
                "WidgetRuntime.swift", "WidgetValidation.swift", "SharedStore.swift", "StarterCards.swift", "SurfaceState.swift",
            ],
            sources: ["Cards.swift", "CompactLayout.swift", "JSONValue.swift", "Models.swift",
                      "ServerDate.swift", "ViewCapabilities.swift", "ViewDocument.swift", "WidgetLinks.swift"]
        ),
        .target(
            name: "OrbiPinUI", dependencies: ["OrbiPinCore"], path: "OrbiPinUI/Sources",
            swiftSettings: [.define("ORBIPIN_OFFLINE_RENDERER")]
        ),
        .executableTarget(name: "OrbiPinRender", dependencies: ["OrbiPinCore", "OrbiPinUI"],
                          path: "OrbiPinRender/Sources"),
        .testTarget(name: "OrbiPinRenderTests", dependencies: ["OrbiPinRender"],
                    path: "OrbiPinRender/Tests"),
    ]
)
