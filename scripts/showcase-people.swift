// showcase-people.swift checks photos for people with the Vision framework, on
// this Mac, to pick showcase folders without them.
//
//   swift scripts/showcase-people.swift <paths-file> <out.jsonl>
//
// paths-file lists one photo per line. Each line of out.jsonl is one photo:
//
//   {"path": "...", "people": false, "signals": [], "aesthetic": 0.62}
//
// It reads the largest preview the file embeds (up to 2400 px; a camera RAW's
// JPEG preview) and looks for faces, bodies and people-like scene labels on
// the whole picture and on six overlapping tiles of it, which finds people a
// few dozen pixels tall. signals says what it found and where; people is true
// for any of it, so it rejects some photos without people too. aesthetic is
// Vision's overall score, from -1 to 1. Look over what it keeps as well:
// people far away, behind glass or in vehicles can pass.
import CoreGraphics
import Foundation
import ImageIO
import Vision

let args = CommandLine.arguments
guard args.count == 3 else {
  FileHandle.standardError.write("usage: showcase-people.swift <paths-file> <out.jsonl>\n".data(using: .utf8)!)
  exit(2)
}
let paths = try! String(contentsOfFile: args[1], encoding: .utf8).split(separator: "\n").map(String.init)
FileManager.default.createFile(atPath: args[2], contents: nil)
let out = FileHandle(forWritingAtPath: args[2])!
let peopleLabels: Set<String> = ["people", "adult", "child", "baby", "crowd", "portrait", "selfie", "teen", "costume"]

// signals returns what Vision finds of people in img, each tagged with where.
func signals(_ img: CGImage, _ at: String) -> [String] {
  let faces = VNDetectFaceRectanglesRequest()
  let humans = VNDetectHumanRectanglesRequest()
  humans.upperBodyOnly = false
  let labels = VNClassifyImageRequest()
  try? VNImageRequestHandler(cgImage: img, options: [:]).perform([faces, humans, labels])
  var found: [String] = []
  for f in faces.results ?? [] { found.append(String(format: "face@%@:%.2f", at, f.confidence)) }
  for h in humans.results ?? [] where h.confidence > 0.1 { found.append(String(format: "body@%@:%.2f", at, h.confidence)) }
  for c in labels.results ?? [] where peopleLabels.contains(c.identifier) && c.confidence > 0.05 {
    found.append(String(format: "%@@%@:%.2f", c.identifier, at, c.confidence))
  }
  return found
}

func check(_ path: String) -> [String: Any] {
  var r: [String: Any] = ["path": path]
  let opts: [CFString: Any] = [
    kCGImageSourceCreateThumbnailFromImageIfAbsent: true,
    kCGImageSourceCreateThumbnailWithTransform: true,
    kCGImageSourceThumbnailMaxPixelSize: 2400,
  ]
  guard let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: path) as CFURL, nil),
    let img = CGImageSourceCreateThumbnailAtIndex(src, 0, opts as CFDictionary)
  else {
    r["error"] = "cannot read the picture"
    r["people"] = true
    return r
  }
  var found = signals(img, "whole")
  let w = Double(img.width), h = Double(img.height)
  let cols = w >= h ? 3 : 2, rows = w >= h ? 2 : 3
  let tw = w / Double(cols) * 1.3, th = h / Double(rows) * 1.3
  for ty in 0..<rows {
    for tx in 0..<cols {
      let x = min(max(0, w / Double(cols) * Double(tx) - tw * 0.115), w - tw)
      let y = min(max(0, h / Double(rows) * Double(ty) - th * 0.115), h - th)
      if let tile = img.cropping(to: CGRect(x: x, y: y, width: tw, height: th)) {
        found += signals(tile, "tile\(tx)\(ty)")
      }
    }
  }
  let aesthetics = VNCalculateImageAestheticsScoresRequest()
  try? VNImageRequestHandler(cgImage: img, options: [:]).perform([aesthetics])
  if let a = aesthetics.results?.first { r["aesthetic"] = Double(a.overallScore) }
  r["signals"] = found
  r["people"] = !found.isEmpty
  return r
}

// Six threads of its own: Vision waits on work it queues, which can stall
// every thread of Dispatch's shared pool.
let lock = NSLock()
var next = 0
let group = DispatchGroup()
for _ in 0..<6 {
  group.enter()
  Thread.detachNewThread {
    while true {
      lock.lock()
      let i = next
      next += 1
      lock.unlock()
      if i >= paths.count { break }
      let r = autoreleasepool { check(paths[i]) }
      let line = try! JSONSerialization.data(withJSONObject: r, options: [.sortedKeys])
      lock.lock()
      out.write(line)
      out.write("\n".data(using: .utf8)!)
      lock.unlock()
    }
    group.leave()
  }
}
group.wait()
