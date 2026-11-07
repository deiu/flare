import FlareKit
import Foundation
import ImageIO
import UniformTypeIdentifiers

// FlareIcon writes the PNG files of AppIcon.iconset into the folder given as
// its one argument. scripts/make-app-icon.sh runs it and then makes
// app/Resources/AppIcon.icns with iconutil. It draws off screen and opens no
// window, so it is safe to run from a terminal or an agent.

// iconutil accepts only these names. A 2x file is drawn at its pixel size,
// so icon_16x16@2x.png is the same picture as icon_32x32.png (ruling R295).
let iconset: [(name: String, pixels: Int)] = [
    ("icon_16x16.png", 16), ("icon_16x16@2x.png", 32),
    ("icon_32x32.png", 32), ("icon_32x32@2x.png", 64),
    ("icon_128x128.png", 128), ("icon_128x128@2x.png", 256),
    ("icon_256x256.png", 256), ("icon_256x256@2x.png", 512),
    ("icon_512x512.png", 512), ("icon_512x512@2x.png", 1024),
]

let args = CommandLine.arguments
guard args.count == 2 else {
    FileHandle.standardError.write(Data("usage: FlareIcon <folder>/AppIcon.iconset\n".utf8))
    exit(2)
}
let folder = URL(fileURLWithPath: args[1], isDirectory: true)
do {
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
} catch {
    FileHandle.standardError.write(Data("error: \(error)\n".utf8))
    exit(1)
}

for entry in iconset {
    let url = folder.appendingPathComponent(entry.name)
    guard let image = AppIcon.image(pixels: entry.pixels),
        let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil)
    else {
        FileHandle.standardError.write(Data("error: cannot draw \(entry.name)\n".utf8))
        exit(1)
    }
    CGImageDestinationAddImage(dest, image, nil)
    guard CGImageDestinationFinalize(dest) else {
        FileHandle.standardError.write(Data("error: cannot write \(url.path)\n".utf8))
        exit(1)
    }
}
