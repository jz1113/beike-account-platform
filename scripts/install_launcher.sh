#!/bin/bash
# Build a double-clickable Desktop app that starts this project and opens the browser.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="$HOME/Desktop/贝壳协作平台.app"
ICONSET="$(mktemp -d)/AppIcon.iconset"
MASTER="$(mktemp).png"
mkdir -p "$ICONSET" "$APP/Contents/MacOS" "$APP/Contents/Resources"

swift - "$MASTER" << 'EOF'
import AppKit
import Foundation

let size = 1024
let image = NSImage(size: NSSize(width: size, height: size))
image.lockFocus()
NSColor.clear.setFill()
NSRect(x: 0, y: 0, width: size, height: size).fill()
let bg = NSBezierPath(roundedRect: NSRect(x: 64, y: 64, width: 896, height: 896), xRadius: 200, yRadius: 200)
let gradient = NSGradient(colors: [
  NSColor(calibratedRed: 0.09, green: 0.42, blue: 0.90, alpha: 1),
  NSColor(calibratedRed: 0.05, green: 0.62, blue: 0.72, alpha: 1)
])!
gradient.draw(in: bg, angle: -40)
let title = "贝" as NSString
let font = NSFont.systemFont(ofSize: 520, weight: .semibold)
let attrs: [NSAttributedString.Key: Any] = [
  .font: font,
  .foregroundColor: NSColor.white
]
let textSize = title.size(withAttributes: attrs)
title.draw(at: NSPoint(x: (CGFloat(size) - textSize.width) / 2, y: (CGFloat(size) - textSize.height) / 2 - 24), withAttributes: attrs)
image.unlockFocus()
guard let tiff = image.tiffRepresentation,
      let rep = NSBitmapImageRep(data: tiff),
      let png = rep.representation(using: .png, properties: [:]) else {
  fputs("failed to encode icon\n", stderr)
  exit(1)
}
try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
EOF

for spec in "16:icon_16x16.png" "32:icon_16x16@2x.png" "32:icon_32x32.png" "64:icon_32x32@2x.png" "128:icon_128x128.png" "256:icon_128x128@2x.png" "256:icon_256x256.png" "512:icon_256x256@2x.png" "512:icon_512x512.png" "1024:icon_512x512@2x.png"; do
  sips -z "${spec%%:*}" "${spec%%:*}" "$MASTER" --out "$ICONSET/${spec#*:}" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"

cat > "$APP/Contents/Info.plist" << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh-Hans</string>
  <key>CFBundleDisplayName</key>
  <string>贝壳协作平台</string>
  <key>CFBundleExecutable</key>
  <string>launcher</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>local.beike.launcher</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>贝壳协作平台</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSDesktopFolderUsageDescription</key>
  <string>启动器放在桌面，用来打开本机的贝壳供应商协作平台。</string>
  <key>NSDownloadsFolderUsageDescription</key>
  <string>项目位于下载文件夹，启动时需要读取并运行其中的程序。</string>
</dict>
</plist>
EOF

cat > "$APP/Contents/MacOS/launcher" << 'EOF'
#!/bin/bash
BUNDLE="$(cd "$(dirname "$0")/.." && pwd)"
exec /usr/bin/open "$BUNDLE/Resources/start.command"
EOF

python3 - "$APP/Contents/Resources/start.command" "$ROOT" << 'PY'
import pathlib, shlex, sys
dest, root = sys.argv[1], sys.argv[2]
pathlib.Path(dest).write_text(f"""#!/bin/bash
ROOT={shlex.quote(root)}
cd "$ROOT" || {{
  echo "找不到项目目录：$ROOT"
  read -r -p "按回车关闭…"
  exit 1
}}
if ! /usr/bin/python3 "$ROOT/scripts/start.py"; then
  echo
  echo "启动失败。可查看 .runtime/api.log 和 .runtime/frontend.log"
  read -r -p "按回车关闭…"
  exit 1
fi
open "http://127.0.0.1:5178"
echo
echo "已打开 http://127.0.0.1:5178"
echo "可以关闭此窗口，服务会继续在后台运行。"
""", encoding="utf-8")
PY

chmod +x "$APP/Contents/MacOS/launcher" "$APP/Contents/Resources/start.command"
xattr -cr "$APP"
codesign --force --sign - "$APP" >/dev/null
echo "已放到桌面：贝壳协作平台.app"
