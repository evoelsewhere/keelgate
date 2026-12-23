# Native gems compile with the base image's gcc, not with the compiler conda-forge built Ruby with.
# shellcheck shell=bash
find "$T/env/lib/ruby" -name rbconfig.rb -exec sed -i \
  -e 's/[a-z0-9_]*-conda[a-z_-]*-\(gcc\|cc\)\b/gcc/g' -e 's/[a-z0-9_]*-conda[a-z_-]*-\(g++\|c++\)/g++/g' \
  -e 's/[a-z0-9_]*-conda[a-z_-]*-\(ar\|nm\|ranlib\|strip\|ld\|as\|objcopy\|objdump\)\b/\1/g' {} +
