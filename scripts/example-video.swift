// Draws the video of the example "water cycle". It has no words, so it fits
// every language. Needs macOS and ffmpeg:
//   swiftc -O scripts/example-video.swift -o /tmp/draw && /tmp/draw | ffmpeg -y -f rawvideo \
//     -pix_fmt rgba -s 960x540 -r 25 -i - -c:v libx264 -crf 24 -preset slow \
//     -pix_fmt yuv420p -movflags +faststart app/example/water.mp4
import CoreGraphics
import Foundation

let width = 960, height = 540, rate = 25.0, seconds = 24.0
let space = CGColorSpace(name: CGColorSpace.sRGB)!
let c = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                  space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!

func color(_ hex: Int, _ alpha: Double = 1) -> CGColor {
  CGColor(colorSpace: space, components: [CGFloat(hex >> 16 & 255) / 255, CGFloat(hex >> 8 & 255) / 255, CGFloat(hex & 255) / 255, CGFloat(alpha)])!
}
/// 0 before `from`, 1 after `to`, smooth in between.
func ease(_ t: Double, _ from: Double, _ to: Double) -> Double {
  let x = min(max((t - from) / (to - from), 0), 1)
  return x * x * (3 - 2 * x)
}
func circle(_ x: Double, _ y: Double, _ r: Double) { c.fillEllipse(in: CGRect(x: x - r, y: y - r, width: 2 * r, height: 2 * r)) }
func shape(_ points: [(Double, Double)]) {
  c.beginPath()
  c.move(to: CGPoint(x: points[0].0, y: points[0].1))
  for p in points.dropFirst() { c.addLine(to: CGPoint(x: p.0, y: p.1)) }
  c.closePath()
  c.fillPath()
}
func drop(_ x: Double, _ y: Double, _ r: Double) {
  c.beginPath()
  c.move(to: CGPoint(x: x, y: y + 2.2 * r))
  c.addCurve(to: CGPoint(x: x, y: y - r), control1: CGPoint(x: x + 1.5 * r, y: y + 0.3 * r), control2: CGPoint(x: x + 1.2 * r, y: y - r))
  c.addCurve(to: CGPoint(x: x, y: y + 2.2 * r), control1: CGPoint(x: x - 1.2 * r, y: y - r), control2: CGPoint(x: x - 1.5 * r, y: y + 0.3 * r))
  c.fillPath()
}
func river(_ t: Double) -> (Double, Double) { // from the mountain to the sea, on the slope of the meadow
  let u = 0.66 * (1 - t), v = 1 - u
  let x = v * v * v * 350 + 3 * v * v * u * 520 + 3 * v * u * u * 730 + u * u * u * 960
  let y = v * v * v * 112 + 3 * v * v * u * 180 + 3 * v * u * u * 280 + u * u * u * 225
  return (x - 14 * t, y - 10 - 34 * t + 6 * sin(t * 9))
}

for frame in 0..<Int(seconds * rate) {
  let t = Double(frame) / rate
  let dark = ease(t, 10, 13) * (1 - ease(t, 18, 20))
  c.setFillColor(color(0xCFE8EE)); c.fill(CGRect(x: 0, y: 0, width: width, height: height))
  c.setFillColor(color(0x7F9BA6, 0.45 * dark)); c.fill(CGRect(x: 0, y: 0, width: width, height: height))

  // Sun
  let sx = 150.0, sy = 440.0
  c.setStrokeColor(color(0xF2B632)); c.setLineWidth(7); c.setLineCap(.round)
  for i in 0..<12 {
    let a = Double(i) * .pi / 6 + t * 0.12
    let long = 74 + 7 * sin(t * 2.4 + Double(i % 2) * .pi)
    c.move(to: CGPoint(x: sx + 58 * cos(a), y: sy + 58 * sin(a)))
    c.addLine(to: CGPoint(x: sx + long * cos(a), y: sy + long * sin(a)))
  }
  c.strokePath()
  c.setFillColor(color(0xF7C948)); circle(sx, sy, 46)

  // Mountains and meadow
  c.setFillColor(color(0x8FA3A0)); shape([(600, 130), (770, 370), (960, 150), (960, 100), (600, 100)])
  c.setFillColor(color(0x6F8783)); shape([(720, 130), (890, 320), (1010, 150), (1010, 100), (720, 100)])
  c.setFillColor(color(0xF6FAF9)); shape([(770, 370), (734, 319), (757, 330), (772, 314), (789, 328), (815, 321)])
  // Sea
  for (layer, hex) in [0x3E8FB8, 0x2F7CA6].enumerated() {
    c.setFillColor(color(hex)); c.beginPath(); c.move(to: CGPoint(x: 0, y: 0))
    let base = 140.0 - Double(layer) * 34
    for x in stride(from: 0.0, through: 620, by: 8) {
        c.addLine(to: CGPoint(x: x, y: base + 5 * sin(x / 34 + t * 1.6 + Double(layer) * 2)))
    }
    c.addLine(to: CGPoint(x: 620, y: 0)); c.closePath(); c.fillPath()
  }

  c.setFillColor(color(0x5E9B62))
  c.beginPath(); c.move(to: CGPoint(x: 290, y: 0)); c.addLine(to: CGPoint(x: 350, y: 112))
  c.addCurve(to: CGPoint(x: 960, y: 225), control1: CGPoint(x: 520, y: 180), control2: CGPoint(x: 730, y: 280))
  c.addLine(to: CGPoint(x: 960, y: 0)); c.closePath(); c.fillPath()

  // River, fills after the rain
  let flow = ease(t, 16, 21)
  if flow > 0 {
    c.setStrokeColor(color(0x3E8FB8)); c.setLineCap(.round)
    let n = 60
    for i in 0..<Int(Double(n) * flow) {
      let a = river(Double(i) / Double(n)), b = river(Double(i + 1) / Double(n))
      c.setLineWidth(9 + 15 * Double(i) / Double(n))
      c.move(to: CGPoint(x: a.0, y: a.1)); c.addLine(to: CGPoint(x: b.0, y: b.1)); c.strokePath()
    }
    c.setStrokeColor(color(0xBFE1EC)); c.setLineWidth(3)
    for i in 0..<6 {
      let p = (Double(i) / 6 + t * 0.22).truncatingRemainder(dividingBy: 1)
      if p < flow - 0.08 {
        let a = river(p), b = river(p + 0.05)
        c.move(to: CGPoint(x: a.0, y: a.1)); c.addLine(to: CGPoint(x: b.0, y: b.1)); c.strokePath()
      }
    }
  }

  // Vapor rises from the sea
  let vapor = ease(t, 1, 2.5) * (1 - ease(t, 10.5, 12))
  for i in 0..<16 {
    let p = (t * 0.17 + Double(i) * 0.381).truncatingRemainder(dividingBy: 1)
    let x = 70 + Double(i * 53 % 250) + 12 * sin(t * 1.4 + Double(i)) + 170 * p * p
    c.setFillColor(color(0xFFFFFF, vapor * 0.95 * sin(p * .pi)))
    circle(x, 145 + 265 * p, 5 + 5 * p)
  }

  // Cloud grows, moves to the mountain and rains
  let grown = ease(t, 5, 10) * (1 - 0.45 * ease(t, 17, 21))
  let cx = 400 + 330 * ease(t, 9, 13), cy = 428.0
  let rain = ease(t, 12.6, 13.6) * (1 - ease(t, 18.5, 20))
  if rain > 0 {
    c.setFillColor(color(0x2F7CA6, rain))
    for i in 0..<34 {
      let p = (t * 1.05 + Double(i) * 0.618).truncatingRemainder(dividingBy: 1)
      drop(cx - 115 + Double(i * 67 % 230) - 14 * p, cy - 30 - 165 * p, 4)
    }
  }
  if grown > 0.01 {
    let gray = ease(t, 10, 13) * (1 - ease(t, 18, 21))
    for (hex, alpha) in [(0xFFFFFF, 1.0), (0x9FB0B8, gray)] {
      c.setFillColor(color(hex, alpha))
      c.beginPath()
      for (x, y, r) in [(-92.0, -8.0, 40.0), (-42, 20, 56), (24, 30, 64), (82, 4, 48), (0, -14, 44)] {
        c.addEllipse(in: CGRect(x: cx + (x - r) * grown, y: cy + (y - r) * grown, width: 2 * r * grown, height: 2 * r * grown))
      }
      c.fillPath(using: .winding)
    }
  }
  FileHandle.standardOutput.write(Data(bytes: c.data!, count: width * height * 4))
}
