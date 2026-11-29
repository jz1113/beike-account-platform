#!/bin/bash
# 按需运行：在桌面生成双击即用的「贝壳AIGC内容管理平台.app」快捷应用（使用项目 admin-web/public/logo.png 图标）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="$HOME/Desktop/贝壳AIGC内容管理平台.app"
LOGO="$ROOT/admin-web/public/logo.png"
ICON_TMP="$(mktemp -d)"
trap 'rm -rf -- "$ICON_TMP"' EXIT
ICONSET="$ICON_TMP/AppIcon.iconset"
mkdir -p "$ICONSET" "$APP/Contents/MacOS" "$APP/Contents/Resources"

if [ -f "$LOGO" ]; then
  for spec in "16:icon_16x16.png" "32:icon_16x16@2x.png" "32:icon_32x32.png" "64:icon_32x32@2x.png" "128:icon_128x128.png" "256:icon_128x128@2x.png" "256:icon_256x256.png" "512:icon_256x256@2x.png" "512:icon_512x512.png" "1024:icon_512x512@2x.png"; do
    sips -z "${spec%%:*}" "${spec%%:*}" "$LOGO" --out "$ICONSET/${spec#*:}" >/dev/null
  done
  iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns"
fi

cat > "$APP/Contents/Info.plist" << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh-Hans</string>
  <key>CFBundleDisplayName</key>
  <string>贝壳AIGC内容管理平台</string>
  <key>CFBundleExecutable</key>
  <string>launcher</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>local.beike.aigc.launcher</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>贝壳AIGC内容管理平台</string>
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
  <string>启动器放在桌面，用来启动本地贝壳AIGC内容管理平台。</string>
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

/usr/bin/python3 - "$APP/Contents/Resources/start.command" "$ROOT" << 'PY'
import pathlib, shlex, sys
dest, root = sys.argv[1], sys.argv[2]
pathlib.Path(dest).write_text(
    f"""#!/bin/bash
ROOT={shlex.quote(root)}
cd "$ROOT" || {{
  echo "找不到项目目录：$ROOT"
  read -r -p "按回车关闭…"
  exit 1
}}
exec /bin/bash "$ROOT/scripts/mac-launcher.sh" toggle
""",
    encoding="utf-8",
)
PY

chmod +x "$APP/Contents/MacOS/launcher" "$APP/Contents/Resources/start.command"
echo "✅ 已在桌面生成快捷应用：$APP"
