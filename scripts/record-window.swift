// record-window.swift records one window to a video with ScreenCaptureKit, for
// scripts/showcase.sh.
//
//   swift scripts/record-window.swift <handshake-dir> <out.mov>
//
// It waits for <handshake-dir>/window.json, which TestShowcaseOnMac writes:
//
//   {"window_id": 1234, "region": {"x": 0, "y": 0, "width": 1760, "height": 990}, "fps": 60}
//
// window_id is the CGWindowID; region is in points from the main display's
// top left corner, as NSGo's window frames are. With "audio": true the
// video carries the window's app's sound as well (scripts/clip-evidence.sh). The video shows that region
// with the window alone drawn in it, over a plain background: other windows,
// notifications and the pointer stay out. The capture runs on the system's
// compositor and hardware encoder, at the display's pixel scale.
//
// It writes <handshake-dir>/recording once frames are arriving, stops when
// <handshake-dir>/done appears, and writes <handshake-dir>/recorder.json with
// how many frames it captured and how evenly.
import CoreMedia
import Foundation
import ScreenCaptureKit

struct Region: Decodable { let x, y, width, height: Double }
struct Handshake: Decodable {
  let window_id: UInt32
  let region: Region
  let fps: Int?
  let audio: Bool?
}

func fail(_ msg: String) -> Never {
  FileHandle.standardError.write("record-window: \(msg)\n".data(using: .utf8)!)
  exit(1)
}

let args = CommandLine.arguments
guard args.count == 3 else { fail("usage: record-window.swift <handshake-dir> <out.mov>") }
let dir = URL(fileURLWithPath: args[1])
let outURL = URL(fileURLWithPath: args[2])
let fm = FileManager.default

// Frame arrival times, for recorder.json.
final class FrameCounter: NSObject, SCStreamOutput {
  let lock = NSLock()
  var stamps: [Double] = []
  var started = false
  let startedSignal = DispatchSemaphore(value: 0)

  func stream(_ stream: SCStream, didOutputSampleBuffer sb: CMSampleBuffer, of type: SCStreamOutputType) {
    guard type == .screen,
      let atts = CMSampleBufferGetSampleAttachmentsArray(sb, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
      let raw = atts.first?[.status] as? Int, SCFrameStatus(rawValue: raw) == .complete
    else { return }
    lock.lock()
    stamps.append(CMSampleBufferGetPresentationTimeStamp(sb).seconds)
    let first = !started
    started = true
    lock.unlock()
    if first { startedSignal.signal() }
  }
}

final class RecordingDelegate: NSObject, SCRecordingOutputDelegate {
  let finished = DispatchSemaphore(value: 0)
  var error: Error?
  func recordingOutput(_ recordingOutput: SCRecordingOutput, didFailWithError error: Error) {
    self.error = error
    finished.signal()
  }
  func recordingOutputDidFinishRecording(_ recordingOutput: SCRecordingOutput) { finished.signal() }
}

func waitForFile(_ name: String, timeout: TimeInterval) -> Bool {
  let path = dir.appendingPathComponent(name).path
  let deadline = Date().addingTimeInterval(timeout)
  while Date() < deadline {
    if fm.fileExists(atPath: path) { return true }
    Thread.sleep(forTimeInterval: 0.05)
  }
  return false
}

// The run may end before its window opens: done then stops the wait.
let windowDeadline = Date().addingTimeInterval(600)
while !fm.fileExists(atPath: dir.appendingPathComponent("window.json").path) {
  if fm.fileExists(atPath: dir.appendingPathComponent("done").path) { fail("the run ended before its window opened") }
  if Date() > windowDeadline { fail("no window.json in \(dir.path)") }
  Thread.sleep(forTimeInterval: 0.05)
}
let hs: Handshake
do {
  hs = try JSONDecoder().decode(Handshake.self, from: Data(contentsOf: dir.appendingPathComponent("window.json")))
} catch { fail("read window.json: \(error)") }

let sem = DispatchSemaphore(value: 0)
var shareable: SCShareableContent?
SCShareableContent.getExcludingDesktopWindows(true, onScreenWindowsOnly: true) { content, err in
  if let err { fail("list windows: \(err)") }
  shareable = content
  sem.signal()
}
sem.wait()
guard let content = shareable else { fail("no shareable content") }
guard let window = content.windows.first(where: { $0.windowID == hs.window_id }) else {
  fail("window \(hs.window_id) is not on screen")
}
let center = CGPoint(x: hs.region.x + hs.region.width / 2, y: hs.region.y + hs.region.height / 2)
guard let display = content.displays.first(where: { $0.frame.contains(center) }) else {
  fail("no display holds the region's center \(center)")
}
let scale: Double = {
  guard let mode = CGDisplayCopyDisplayMode(display.displayID), mode.width > 0 else { return 2 }
  return Double(mode.pixelWidth) / Double(mode.width)
}()

let config = SCStreamConfiguration()
config.sourceRect = CGRect(
  x: hs.region.x - display.frame.minX, y: hs.region.y - display.frame.minY,
  width: hs.region.width, height: hs.region.height)
config.width = Int((hs.region.width * scale).rounded())
config.height = Int((hs.region.height * scale).rounded())
config.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(hs.fps ?? 60))
config.showsCursor = false
config.queueDepth = 8
// The configuration does not retain its color: keep it alive for the run.
let background = CGColor(red: 0.20, green: 0.20, blue: 0.22, alpha: 1)
config.backgroundColor = background
let withAudio = hs.audio ?? false
if withAudio {
  config.capturesAudio = true
  config.sampleRate = 48000
  config.channelCount = 2
}

let filter = SCContentFilter(display: display, including: [window])
let stream = SCStream(filter: filter, configuration: config, delegate: nil)
let counter = FrameCounter()
let delegate = RecordingDelegate()
try? fm.removeItem(at: outURL)
let recConfig = SCRecordingOutputConfiguration()
recConfig.outputURL = outURL
recConfig.outputFileType = .mov
recConfig.videoCodecType = .hevc
let recording = SCRecordingOutput(configuration: recConfig, delegate: delegate)
do {
  try stream.addStreamOutput(counter, type: .screen, sampleHandlerQueue: DispatchQueue(label: "frames"))
  if withAudio {
    try stream.addStreamOutput(counter, type: .audio, sampleHandlerQueue: DispatchQueue(label: "audio"))
  }
  try stream.addRecordingOutput(recording)
} catch { fail("set up the stream: \(error)") }

stream.startCapture { err in
  if let err { fail("start capture: \(err)") }
}
if counter.startedSignal.wait(timeout: .now() + 15) == .timedOut { fail("no frames within 15 s") }
fm.createFile(atPath: dir.appendingPathComponent("recording").path, contents: nil)
print("record-window: recording window \(hs.window_id), \(config.width)x\(config.height) px at \(scale)x\(withAudio ? ", with sound" : "")")

// The run ends with done; a run that never ends it stops after an hour.
_ = waitForFile("done", timeout: 3600)
let stopped = DispatchSemaphore(value: 0)
stream.stopCapture { _ in stopped.signal() }
_ = stopped.wait(timeout: .now() + 15)
if delegate.finished.wait(timeout: .now() + 30) == .timedOut { fail("the recording did not finish") }
if let err = delegate.error { fail("recording: \(err)") }

counter.lock.lock()
let stamps = counter.stamps
counter.lock.unlock()
var intervals: [Double] = []
for i in 1..<max(1, stamps.count) { intervals.append((stamps[i] - stamps[i - 1]) * 1000) }
intervals.sort()
func pct(_ p: Double) -> Double {
  intervals.isEmpty ? 0 : intervals[min(intervals.count - 1, Int((Double(intervals.count) * p).rounded(.up)) - 1)]
}
let seconds = stamps.count > 1 ? stamps.last! - stamps.first! : 0
let summary: [String: Any] = [
  "file": outURL.path,
  "width": config.width,
  "height": config.height,
  "frames": stamps.count,
  "seconds": seconds,
  "fps": seconds > 0 ? Double(stamps.count - 1) / seconds : 0,
  "interval_p50_ms": pct(0.5),
  "interval_p95_ms": pct(0.95),
  "interval_max_ms": intervals.last ?? 0,
]
let json = try! JSONSerialization.data(withJSONObject: summary, options: [.prettyPrinted, .sortedKeys])
try! json.write(to: dir.appendingPathComponent("recorder.json"))
withExtendedLifetime(background) {}
print("record-window: \(stamps.count) frames in \(String(format: "%.1f", seconds)) s -> \(outURL.path)")
