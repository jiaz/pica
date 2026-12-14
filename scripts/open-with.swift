// open-with.swift prints what LaunchServices offers for each file it is given:
// the app a double-click opens it in, and the apps Finder's Open With lists.
//
//   swift scripts/open-with.swift <file>...
//
// One line per file, then one per app, the default marked with *:
//
//   IMG_0002.mp4  public.mpeg-4
//     * com.apple.QuickTimePlayerX  /System/Applications/QuickTime Player.app
//       com.flintwright.pica        /Applications/Pica.app
//
// Run it before and after installing a build, in a test VM rather than on a
// Mac whose Pica is the stable app: installing registers the build's file types
// under the same bundle id.
import AppKit
import UniformTypeIdentifiers

let files = CommandLine.arguments.dropFirst()
if files.isEmpty {
  FileHandle.standardError.write("usage: swift scripts/open-with.swift <file>...\n".data(using: .utf8)!)
  exit(2)
}

func describe(_ app: URL) -> String {
  let id = Bundle(url: app)?.bundleIdentifier ?? "?"
  return id.padding(toLength: max(id.count, 28), withPad: " ", startingAt: 0) + "  " + app.path
}

for path in files {
  let url = URL(fileURLWithPath: path)
  let type = (try? url.resourceValues(forKeys: [.contentTypeKey]))?.contentType?.identifier ?? "?"
  print("\(url.lastPathComponent)  \(type)")
  let preferred = NSWorkspace.shared.urlForApplication(toOpen: url)
  let apps = NSWorkspace.shared.urlsForApplications(toOpen: url)
  if apps.isEmpty {
    print("    (no app)")
  }
  for app in apps {
    print("  \(app == preferred ? "*" : " ") \(describe(app))")
  }
  if let preferred, !apps.contains(preferred) {
    print("  * \(describe(preferred))")
  }
}
