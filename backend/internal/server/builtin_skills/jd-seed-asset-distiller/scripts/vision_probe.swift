import Foundation
import Vision
import AppKit
import CoreImage

struct JointInfo: Codable {
    let x: Double
    let y: Double
    let confidence: Float
}

struct ImageAnalysis: Codable {
    let path: String
    let ok: Bool
    let width: Int
    let height: Int
    let faceCount: Int
    let maxFaceAreaRatio: Double
    let topHeadMargin: Double
    let hasBodyPose: Bool
    let isHandNearFace: Bool
    let torsoLen: Double
    let thighToTorsoRatio: Double
    let footBottomY: Double
    let joints: [String: JointInfo]
    let personAreaRatio: Double
    let margins: [String: Double]
    let personMaskB64: String
    let textCount: Int
    let meaningfulTextCount: Int
    let textAreaRatio: Double
    let meaningfulTextAreaRatio: Double
    let sampleTexts: [String]
    let meaningfulTexts: [String]
    let colors: [String: String]
    let meanLuma: Double
    let fgInstanceCount: Int
    let fgAreaRatio: Double
    let fgTouchCorners: Int
    let fgBbox: [Double]
    let topLabels: [String: Double]
    let handCount: Int
    let maxHandJointCount: Int
    let handNearUpperCenter: Bool
    let dhash: String
    let error: String?
}

func computeDhash64(cgImg: CGImage) -> String {
    let w = 9, h = 8
    var gray = [UInt8](repeating: 0, count: w * h)
    if let ctx = CGContext(
        data: &gray, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w,
        space: CGColorSpaceCreateDeviceGray(),
        bitmapInfo: CGImageAlphaInfo.none.rawValue
    ) {
        ctx.interpolationQuality = .low
        ctx.draw(cgImg, in: CGRect(x: 0, y: 0, width: w, height: h))
    } else {
        return ""
    }
    var hash: UInt64 = 0
    var bit: UInt64 = 0
    for y in 0..<h {
        let rowOffset = y * w
        for x in 0..<(w - 1) {
            if gray[rowOffset + x] > gray[rowOffset + x + 1] {
                hash |= (1 << bit)
            }
            bit += 1
        }
    }
    return String(format: "%016llx", hash)
}

func detectHandPose(cgImg: CGImage) -> (Int, Int, Bool) {
    let handReq = VNDetectHumanHandPoseRequest()
    handReq.maximumHandCount = 2
    let h = VNImageRequestHandler(cgImage: cgImg, options: [:])
    do {
        try h.perform([handReq])
    } catch {
        return (0, 0, false)
    }
    var handCount = 0
    var maxJoints = 0
    var nearUpperCenter = false
    for obs in (handReq.results ?? []) {
        guard let pts = try? obs.recognizedPoints(.all) else { continue }
        var cnt = 0
        var sumX = 0.0
        var sumY = 0.0
        for (_, pt) in pts where pt.confidence >= 0.30 {
            cnt += 1
            sumX += Double(pt.location.x)
            sumY += (1.0 - Double(pt.location.y))
        }
        if cnt >= 5 {
            handCount += 1
            if cnt > maxJoints { maxJoints = cnt }
            let cx = sumX / Double(cnt)
            let cy = sumY / Double(cnt)
            if cnt >= 6 && cx >= 0.22 && cx <= 0.78 && cy >= 0.02 && cy <= 0.42 {
                nearUpperCenter = true
            }
        }
    }
    return (handCount, maxJoints, nearUpperCenter)
}

func inspectForegroundAndLabels(cgImg: CGImage) -> (Int, Double, Int, [Double], [String: Double]) {
    let clsReq = VNClassifyImageRequest()
    var instCount = 0
    var fgAreaRatio = 0.0
    var fgTouchCorners = 0
    var fgBbox: [Double] = []
    if #available(macOS 14.0, *) {
        let fgReq = VNGenerateForegroundInstanceMaskRequest()
        let h = VNImageRequestHandler(cgImage: cgImg, options: [:])
        try? h.perform([clsReq, fgReq])
        if let obs = fgReq.results?.first {
            instCount = obs.allInstances.count
            let pb = obs.instanceMask
            CVPixelBufferLockBaseAddress(pb, .readOnly)
            let mw = CVPixelBufferGetWidth(pb)
            let mh = CVPixelBufferGetHeight(pb)
            let bpr = CVPixelBufferGetBytesPerRow(pb)
            if let base = CVPixelBufferGetBaseAddress(pb), mw > 0, mh > 0 {
                let ptr = base.assumingMemoryBound(to: UInt8.self)
                var fgPx = 0
                var minX = mw, maxX = -1, minY = mh, maxY = -1
                for y in 0..<mh {
                    let row = ptr + y * bpr
                    for x in 0..<mw {
                        if row[x] > 0 {
                            fgPx += 1
                            if x < minX { minX = x }
                            if x > maxX { maxX = x }
                            if y < minY { minY = y }
                            if y > maxY { maxY = y }
                        }
                    }
                }
                fgAreaRatio = Double(fgPx) / Double(mw * mh)
                if fgPx > 0 && maxX >= minX && maxY >= minY {
                    fgBbox = [
                        Double(minX) / Double(mw),
                        Double(minY) / Double(mh),
                        Double(maxX + 1) / Double(mw),
                        Double(maxY + 1) / Double(mh),
                    ]
                }
                let mx = min(2, mw - 1), my = min(2, mh - 1)
                let corners = [(mx, my), (mw - 1 - mx, my), (mx, mh - 1 - my), (mw - 1 - mx, mh - 1 - my)]
                for (cx, cy) in corners {
                    if ptr[cy * bpr + cx] > 0 {
                        fgTouchCorners += 1
                    }
                }
            }
            CVPixelBufferUnlockBaseAddress(pb, .readOnly)
        }
    } else {
        let h = VNImageRequestHandler(cgImage: cgImg, options: [:])
        try? h.perform([clsReq])
    }
    var labels: [String: Double] = [:]
    for item in (clsReq.results ?? []).filter({ $0.confidence >= 0.12 }).prefix(8) {
        labels[item.identifier] = Double(item.confidence)
    }
    return (instCount, fgAreaRatio, fgTouchCorners, fgBbox, labels)
}

func rgbToHex(_ r: Double, _ g: Double, _ b: Double) -> String {
    let ri = max(0, min(255, Int(round(r * 255.0))))
    let gi = max(0, min(255, Int(round(g * 255.0))))
    let bi = max(0, min(255, Int(round(b * 255.0))))
    return String(format: "#%02X%02X%02X", ri, gi, bi)
}

func isMeaningfulText(_ raw: String, boxArea: Double) -> Bool {
    let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if s.isEmpty { return false }
    for scalar in s.unicodeScalars {
        let v = scalar.value
        if (v >= 0x4E00 && v <= 0x9FFF) || (v >= 0x3400 && v <= 0x4DBF) {
            return true
        }
    }
    let letters = s.unicodeScalars.filter { CharacterSet.letters.contains($0) && $0.isASCII }.count
    let digits = s.unicodeScalars.filter { CharacterSet.decimalDigits.contains($0) && $0.isASCII }.count
    let stripped = s.replacingOccurrences(of: " ", with: "").lowercased()
    let noiseTokens: Set<String> = ["i", "ii", "iii", "1", "11", "111", "l", "ll", "lll", "o", "0"]
    if noiseTokens.contains(stripped) && boxArea < 0.008 {
        return false
    }
    if letters >= 3 {
        return true
    }
    if (letters + digits) >= 4 && boxArea >= 0.0015 {
        return true
    }
    if boxArea >= 0.012 && (letters >= 2 || digits >= 2) {
        return true
    }
    return false
}

func encodeMaskPngBase64(_ buf: [UInt8], width: Int, height: Int) -> String {
    var copy = buf
    guard let provider = CGDataProvider(data: Data(bytes: &copy, count: copy.count) as CFData),
          let cg = CGImage(
              width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 8, bytesPerRow: width,
              space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.none.rawValue),
              provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent
          ) else {
        return ""
    }
    let rep = NSBitmapImageRep(cgImage: cg)
    guard let png = rep.representation(using: .png, properties: [:]) else {
        return ""
    }
    return png.base64EncodedString()
}

func analyzeSingleImage(path: String, accurateOCR: Bool, subjectOnly: Bool, supplementOnly: Bool) -> ImageAnalysis {
    let url = URL(fileURLWithPath: path)
    guard let nsImg = NSImage(contentsOf: url),
          let cgImg = nsImg.cgImage(forProposedRect: nil, context: nil, hints: nil) else {
        return ImageAnalysis(
            path: path, ok: false, width: 0, height: 0,
            faceCount: 0, maxFaceAreaRatio: 0, topHeadMargin: 1.0,
            hasBodyPose: false, isHandNearFace: false, torsoLen: 0, thighToTorsoRatio: 1.0, footBottomY: 0,
            joints: [:], personAreaRatio: 0, margins: [:], personMaskB64: "",
            textCount: 0, meaningfulTextCount: 0, textAreaRatio: 0, meaningfulTextAreaRatio: 0,
            sampleTexts: [], meaningfulTexts: [],
            colors: [:], meanLuma: 0,
            fgInstanceCount: 0, fgAreaRatio: 0.0, fgTouchCorners: 0, fgBbox: [], topLabels: [:],
            handCount: 0, maxHandJointCount: 0, handNearUpperCenter: false, dhash: "",
            error: "cannot_decode_image"
        )
    }

    let w = cgImg.width
    let h = cgImg.height
    let imgDhash = computeDhash64(cgImg: cgImg)

    if supplementOnly {
        let (fgInst, fgArea, fgCorners, fgBox, topLbls) = inspectForegroundAndLabels(cgImg: cgImg)
        let (hCnt, maxHJ, hUpper) = detectHandPose(cgImg: cgImg)
        return ImageAnalysis(
            path: path, ok: true, width: w, height: h,
            faceCount: 0, maxFaceAreaRatio: 0, topHeadMargin: 1.0,
            hasBodyPose: false, isHandNearFace: false, torsoLen: 0, thighToTorsoRatio: 1.0, footBottomY: 0,
            joints: [:], personAreaRatio: 0, margins: [:], personMaskB64: "",
            textCount: 0, meaningfulTextCount: 0, textAreaRatio: 0, meaningfulTextAreaRatio: 0,
            sampleTexts: [], meaningfulTexts: [],
            colors: [:], meanLuma: 0,
            fgInstanceCount: fgInst, fgAreaRatio: fgArea, fgTouchCorners: fgCorners, fgBbox: fgBox, topLabels: topLbls,
            handCount: hCnt, maxHandJointCount: maxHJ, handNearUpperCenter: hUpper, dhash: imgDhash,
            error: nil
        )
    }

    if subjectOnly {
        let (fgInst, fgArea, fgCorners, fgBox, topLbls) = inspectForegroundAndLabels(cgImg: cgImg)
        return ImageAnalysis(
            path: path, ok: true, width: w, height: h,
            faceCount: 0, maxFaceAreaRatio: 0, topHeadMargin: 1.0,
            hasBodyPose: false, isHandNearFace: false, torsoLen: 0, thighToTorsoRatio: 1.0, footBottomY: 0,
            joints: [:], personAreaRatio: 0, margins: [:], personMaskB64: "",
            textCount: 0, meaningfulTextCount: 0, textAreaRatio: 0, meaningfulTextAreaRatio: 0,
            sampleTexts: [], meaningfulTexts: [],
            colors: [:], meanLuma: 0,
            fgInstanceCount: fgInst, fgAreaRatio: fgArea, fgTouchCorners: fgCorners, fgBbox: fgBox, topLabels: topLbls,
            handCount: 0, maxHandJointCount: 0, handNearUpperCenter: false, dhash: imgDhash,
            error: nil
        )
    }

    let faceReq = VNDetectFaceRectanglesRequest()
    let poseReq = VNDetectHumanBodyPoseRequest()
    let textReq = VNRecognizeTextRequest()
    textReq.recognitionLevel = accurateOCR ? .accurate : .fast
    textReq.recognitionLanguages = ["zh-Hans", "en-US"]
    textReq.usesLanguageCorrection = accurateOCR

    let segReq = VNGeneratePersonSegmentationRequest()
    segReq.qualityLevel = .balanced
    segReq.outputPixelFormat = kCVPixelFormatType_OneComponent8

    let handler = VNImageRequestHandler(cgImage: cgImg, options: [:])
    do {
        try handler.perform([faceReq, poseReq, textReq, segReq])
    } catch {
        return ImageAnalysis(
            path: path, ok: false, width: w, height: h,
            faceCount: 0, maxFaceAreaRatio: 0, topHeadMargin: 1.0,
            hasBodyPose: false, isHandNearFace: false, torsoLen: 0, thighToTorsoRatio: 1.0, footBottomY: 0,
            joints: [:], personAreaRatio: 0, margins: [:], personMaskB64: "",
            textCount: 0, meaningfulTextCount: 0, textAreaRatio: 0, meaningfulTextAreaRatio: 0,
            sampleTexts: [], meaningfulTexts: [],
            colors: [:], meanLuma: 0,
            fgInstanceCount: 0, fgAreaRatio: 0.0, fgTouchCorners: 0, fgBbox: [], topLabels: [:],
            handCount: 0, maxHandJointCount: 0, handNearUpperCenter: false, dhash: imgDhash,
            error: error.localizedDescription
        )
    }

    let faces = faceReq.results ?? []
    var maxFaceArea = 0.0
    var minTopMargin = 1.0
    for f in faces {
        let b = f.boundingBox
        let area = Double(b.width * b.height)
        if area > maxFaceArea { maxFaceArea = area }
        let topDist = 1.0 - Double(b.origin.y + b.height)
        if topDist < minTopMargin { minTopMargin = topDist }
    }

    var jointsMap: [String: JointInfo] = [:]
    var bestSpan = 0.0
    for pose in (poseReq.results ?? []) {
        guard let pts = try? pose.recognizedPoints(.all) else { continue }
        var tmpMap: [String: JointInfo] = [:]
        var ys: [Double] = []
        for (k, pt) in pts where pt.confidence > 0.2 {
            let yTop = 1.0 - Double(pt.location.y)
            tmpMap[k.rawValue.rawValue] = JointInfo(
                x: Double(pt.location.x),
                y: yTop,
                confidence: pt.confidence
            )
            ys.append(yTop)
        }
        if let minY = ys.min(), let maxY = ys.max() {
            let span = maxY - minY
            if span > bestSpan && tmpMap.count >= 4 {
                bestSpan = span
                jointsMap = tmpMap
            }
        }
    }
    if bestSpan < 0.12 {
        jointsMap = [:]
    }

    var isHandNearFace = false
    let headPt = jointsMap["head_joint"] ?? jointsMap["neck_1_joint"]
    if let hp = headPt {
        for hk in ["left_hand_joint", "right_hand_joint"] {
            if let wpt = jointsMap[hk] {
                let d = hypot(wpt.x - hp.x, wpt.y - hp.y)
                if d < 0.145 && wpt.y <= (hp.y + 0.08) {
                    isHandNearFace = true
                }
            }
        }
    }

    let defaultShY = ((jointsMap["left_shoulder_1_joint"]?.y ?? 0.25) + (jointsMap["right_shoulder_1_joint"]?.y ?? 0.25)) * 0.5
    let neckY = jointsMap["neck_1_joint"]?.y ?? defaultShY
    let hipY = jointsMap["root"]?.y ?? jointsMap["left_upLeg_joint"]?.y ?? jointsMap["right_upLeg_joint"]?.y ?? 0.52
    let torsoLen = max(0.06, abs(hipY - neckY))
    var thighProj = torsoLen
    let lkY = jointsMap["left_leg_joint"]?.y
    let rkY = jointsMap["right_leg_joint"]?.y
    if let lky = lkY, let rky = rkY {
        thighProj = max(abs(lky - hipY), abs(rky - hipY))
    } else if let kY = lkY ?? rkY {
        thighProj = abs(kY - hipY)
    }
    let thighToTorso = thighProj / torsoLen
    let footBottomY = max(jointsMap["left_foot_joint"]?.y ?? 0.0, jointsMap["right_foot_joint"]?.y ?? 0.0)

    let texts = textReq.results ?? []
    var textArea = 0.0
    var mTextArea = 0.0
    var samples: [String] = []
    var mSamples: [String] = []
    var mCount = 0
    for t in texts {
        let minConf: Float = accurateOCR ? 0.45 : 0.35
        if let cand = t.topCandidates(1).first, cand.confidence >= minConf {
            let s = cand.string.trimmingCharacters(in: .whitespacesAndNewlines)
            if !s.isEmpty {
                let b = t.boundingBox
                let area = Double(b.width * b.height)
                textArea += area
                if samples.count < 8 { samples.append(s) }
                if isMeaningfulText(s, boxArea: area) {
                    mCount += 1
                    mTextArea += area
                    if mSamples.count < 8 { mSamples.append(s) }
                }
            }
        }
    }

    let sw = 96, sh = 128
    var rgba = [UInt8](repeating: 0, count: sw * sh * 4)
    if let ctx = CGContext(
        data: &rgba, width: sw, height: sh, bitsPerComponent: 8, bytesPerRow: sw * 4,
        space: CGColorSpaceCreateDeviceRGB(),
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    ) {
        ctx.draw(cgImg, in: CGRect(x: 0, y: 0, width: sw, height: sh))
    }

    var maskBuf = [UInt8](repeating: 0, count: sw * sh)
    if let segObs = segReq.results?.first {
        let pb = segObs.pixelBuffer
        let ciMask = CIImage(cvPixelBuffer: pb)
        let ciCtx = CIContext(options: nil)
        let sx = CGFloat(sw) / ciMask.extent.width
        let sy = CGFloat(sh) / ciMask.extent.height
        let scaled = ciMask.transformed(by: CGAffineTransform(scaleX: sx, y: sy))
        if let maskCg = ciCtx.createCGImage(scaled, from: CGRect(x: 0, y: 0, width: sw, height: sh)),
           let mCtx = CGContext(
               data: &maskBuf, width: sw, height: sh, bitsPerComponent: 8, bytesPerRow: sw,
               space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGImageAlphaInfo.none.rawValue
           ) {
            mCtx.draw(maskCg, in: CGRect(x: 0, y: 0, width: sw, height: sh))
        }
    }

    var pCount = 0
    var minX = sw, maxX = -1, minY = sh, maxY = -1
    var lumaSum = 0.0

    let shoulderY = jointsMap["neck_1_joint"]?.y ?? 0.25
    let ankleY = footBottomY > 0.1 ? footBottomY : 0.85

    var upR = 0.0, upG = 0.0, upB = 0.0, upN = 0.0
    var loR = 0.0, loG = 0.0, loB = 0.0, loN = 0.0
    var ftR = 0.0, ftG = 0.0, ftB = 0.0, ftN = 0.0
    var bguR = 0.0, bguG = 0.0, bguB = 0.0, bguN = 0.0
    var bglR = 0.0, bglG = 0.0, bglB = 0.0, bglN = 0.0

    for y in 0..<sh {
        let yn = Double(y) / Double(sh)
        for x in 0..<sw {
            let idx = (y * sw + x) * 4
            let r = Double(rgba[idx]) / 255.0
            let g = Double(rgba[idx + 1]) / 255.0
            let b = Double(rgba[idx + 2]) / 255.0
            lumaSum += (0.299 * r + 0.587 * g + 0.114 * b) * 255.0

            let isPerson = maskBuf[y * sw + x] > 128
            if isPerson {
                pCount += 1
                if x < minX { minX = x }
                if x > maxX { maxX = x }
                if y < minY { minY = y }
                if y > maxY { maxY = y }
                if yn >= shoulderY && yn <= hipY {
                    upR += r; upG += g; upB += b; upN += 1
                } else if yn > hipY && yn <= min(0.95, ankleY) {
                    loR += r; loG += g; loB += b; loN += 1
                } else if yn > ankleY {
                    ftR += r; ftG += g; ftB += b; ftN += 1
                }
            } else {
                if yn < 0.65 {
                    bguR += r; bguG += g; bguB += b; bguN += 1
                } else {
                    bglR += r; bglG += g; bglB += b; bglN += 1
                }
            }
        }
    }

    let totalPx = Double(sw * sh)
    let pRatio = Double(pCount) / totalPx
    var margins: [String: Double] = ["top": 1.0, "bottom": 1.0, "left": 1.0, "right": 1.0]
    if pCount > 20 {
        let topM = Double(minY) / Double(sh)
        margins["top"] = min(topM, minTopMargin)
        margins["bottom"] = Double(sh - 1 - maxY) / Double(sh)
        margins["left"] = Double(minX) / Double(sw)
        margins["right"] = Double(sw - 1 - maxX) / Double(sw)
    }

    var colors: [String: String] = [:]
    if upN > 10 { colors["upper_garment"] = rgbToHex(upR/upN, upG/upN, upB/upN) }
    if loN > 10 { colors["lower_garment"] = rgbToHex(loR/loN, loG/loN, loB/loN) }
    if ftN > 5  { colors["footwear"] = rgbToHex(ftR/ftN, ftG/ftN, ftB/ftN) }
    if bguN > 20 { colors["bg_upper"] = rgbToHex(bguR/bguN, bguG/bguN, bguB/bguN) }
    if bglN > 20 { colors["bg_lower"] = rgbToHex(bglR/bglN, bglG/bglN, bglB/bglN) }

    let maskB64 = pCount > 20 ? encodeMaskPngBase64(maskBuf, width: sw, height: sh) : ""

    var fgInst = 0
    var fgArea = 0.0
    var fgCorners = 0
    var fgBox: [Double] = []
    var topLbls: [String: Double] = [:]
    var handCnt = 0
    var maxHandJoints = 0
    var handUpperCenter = false
    if jointsMap.count < 5 && faces.isEmpty {
        (fgInst, fgArea, fgCorners, fgBox, topLbls) = inspectForegroundAndLabels(cgImg: cgImg)
        (handCnt, maxHandJoints, handUpperCenter) = detectHandPose(cgImg: cgImg)
    } else if isHandNearFace || jointsMap["head_joint"] == nil {
        (handCnt, maxHandJoints, handUpperCenter) = detectHandPose(cgImg: cgImg)
    }

    return ImageAnalysis(
        path: path, ok: true, width: w, height: h,
        faceCount: faces.count, maxFaceAreaRatio: maxFaceArea,
        topHeadMargin: minTopMargin,
        hasBodyPose: !jointsMap.isEmpty,
        isHandNearFace: isHandNearFace,
        torsoLen: torsoLen,
        thighToTorsoRatio: thighToTorso,
        footBottomY: footBottomY,
        joints: jointsMap,
        personAreaRatio: pRatio, margins: margins,
        personMaskB64: maskB64,
        textCount: samples.count, meaningfulTextCount: mCount,
        textAreaRatio: textArea, meaningfulTextAreaRatio: mTextArea,
        sampleTexts: samples, meaningfulTexts: mSamples,
        colors: colors, meanLuma: lumaSum / totalPx,
        fgInstanceCount: fgInst, fgAreaRatio: fgArea, fgTouchCorners: fgCorners, fgBbox: fgBox, topLabels: topLbls,
        handCount: handCnt, maxHandJointCount: maxHandJoints, handNearUpperCenter: handUpperCenter, dhash: imgDhash,
        error: nil
    )
}

var accurateMode = false
var subjectOnlyMode = false
var supplementOnlyMode = false
var jsonArgPath: String? = nil
for arg in CommandLine.arguments.dropFirst() {
    if arg == "--accurate" {
        accurateMode = true
    } else if arg == "--subject-only" {
        subjectOnlyMode = true
    } else if arg == "--v7-supplement" {
        supplementOnlyMode = true
    } else {
        jsonArgPath = arg
    }
}

guard let inputPath = jsonArgPath else {
    fputs("Usage: vision_probe [--accurate] [--subject-only] [--v7-supplement] <paths_json_file>\n", stderr)
    exit(1)
}

let inputData = try Data(contentsOf: URL(fileURLWithPath: inputPath))
let paths = try JSONDecoder().decode([String].self, from: inputData)

var results = Array<ImageAnalysis?>(repeating: nil, count: paths.count)
let queue = DispatchQueue(label: "vision.lock")
DispatchQueue.concurrentPerform(iterations: paths.count) { i in
    let res = analyzeSingleImage(path: paths[i], accurateOCR: accurateMode, subjectOnly: subjectOnlyMode, supplementOnly: supplementOnlyMode)
    queue.sync { results[i] = res }
}

let finalResults = results.compactMap { $0 }
let encoder = JSONEncoder()
let outData = try encoder.encode(finalResults)
FileHandle.standardOutput.write(outData)
