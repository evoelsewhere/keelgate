# Shared by the tools that bring the Debian libraries of debs.txt. desktop_libs copies them beside the tool and writes
# env.sh, which a wrapper sources so that only the tool's own programs see them. Sourced by tool/hook.sh.
# shellcheck shell=bash
# build.sh sets T, DL, NAME and triplet.
# shellcheck disable=SC2154

desktop_libs() {
  local root=$DL/root dir
  mkdir -p "$T/lib" "$T/share" "$T/etc"
  for dir in "$root/usr/lib/$triplet" "$root/lib/$triplet"; do
    if [ -d "$dir" ]; then cp -a "$dir/." "$T/lib/"; fi
  done
  for dir in fonts X11 glib-2.0 mime alsa icu libdrm; do
    if [ -d "$root/usr/share/$dir" ]; then cp -a "$root/usr/share/$dir" "$T/share/"; fi
  done
  if [ -d "$root/etc/alsa" ]; then cp -a "$root/etc/alsa" "$T/etc/"; fi

  cat > "$T/fonts.conf" <<XML
<?xml version="1.0"?>
<fontconfig>
  <dir>$T/share/fonts</dir>
  <dir>/usr/share/fonts</dir>
  <cachedir>/tmp/keelgate-fontconfig-$NAME</cachedir>
  <alias><family>sans-serif</family><prefer><family>Liberation Sans</family><family>DejaVu Sans</family><family>Noto Color Emoji</family></prefer></alias>
  <alias><family>serif</family><prefer><family>Liberation Serif</family><family>DejaVu Serif</family></prefer></alias>
  <alias><family>monospace</family><prefer><family>Liberation Mono</family><family>DejaVu Sans Mono</family></prefer></alias>
</fontconfig>
XML

  # The folders that hold libraries, which the loader searches. Plugin folders are loaded by path.
  local paths=$T/lib
  for dir in "$T"/lib/*/; do
    if compgen -G "${dir}*.so*" > /dev/null; then paths=$paths:${dir%/}; fi
  done
  cat > "$T/env.sh" <<SH
export LD_LIBRARY_PATH=$paths
export FONTCONFIG_FILE=$T/fonts.conf
export XDG_DATA_DIRS=$T/share:/usr/local/share:/usr/share
export GSETTINGS_SCHEMA_DIR=$T/share/glib-2.0/schemas
export GST_PLUGIN_SYSTEM_PATH_1_0=$T/lib/gstreamer-1.0
export GST_PLUGIN_SCANNER=$T/lib/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner
export GST_REGISTRY=/tmp/keelgate-gstreamer-$NAME.bin
SH
}

# wrap_in_place FILE: FILE runs with env.sh, the program moves to FILE.bin.
wrap_in_place() {
  mv "$1" "$1.bin"
  printf '#!/bin/sh\n. %s/env.sh\nexec %s.bin "$@"\n' "$T" "$1" > "$1"
  chmod 0755 "$1"
}
