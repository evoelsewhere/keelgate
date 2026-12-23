# The entry points of the semgrep package, with the shebang of the fixed path. semgrep starts pysemgrep by name.
# shellcheck shell=bash
for entry in semgrep:entrypoint pysemgrep:pysemgrep; do
  printf '#!%s/env/bin/python\nfrom semgrep.console_scripts.%s import main\nmain()\n' "$T" "${entry#*:}" \
    > "$T/env/bin/${entry%:*}"
  chmod 0755 "$T/env/bin/${entry%:*}"
done
