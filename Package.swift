// swift-tools-version: 5.9
import PackageDescription

// Compile the native shell for CodeQL. deploy/macos assembles the runnable
// application with the Go backend, dashboard, database and signing metadata.
let package = Package(
    name: "FindASO",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(
            name: "FindASO", path: "macos",
            exclude: [
                "Info.plist", "bench.swift.in", "check.py", "dependencies.sh",
                "icon.swift.in", "keyword.swift.in", "measure.py", "notices.py", "release.sh",
                "smoke.py", "source.py", "workload.go.in", "workload.sh"
            ]
        )
    ]
)
