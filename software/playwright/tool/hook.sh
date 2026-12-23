# PLAYWRIGHT_BROWSERS_PATH is one folder, and each browser is a tool of its own. This folder links every revision a
# browser tool can hold to that tool's folder; a link to a tool the sandbox does not have leads nowhere.
# shellcheck shell=bash
mkdir -p "$T/browsers"
cp -a "$DL"/unpack/. "$T/browsers/"
while read -r tool dir; do
  ln -s "/opt/keelgate/software/$tool/browsers/$dir" "$T/browsers/$dir"
done < /src/version/links
