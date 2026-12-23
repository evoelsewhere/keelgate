# Packages with C code compile with the base image's gcc, not with the compiler conda-forge built Python with.
# shellcheck shell=bash
find "$T"/env/lib/python3.* -maxdepth 1 -name '_sysconfigdata*.py' -exec sed -i \
  -e 's/[a-z0-9_]*-conda[a-z_-]*-\(gcc\|cc\)\b/gcc/g' -e 's/[a-z0-9_]*-conda[a-z_-]*-\(g++\|c++\)/g++/g' \
  -e 's/[a-z0-9_]*-conda[a-z_-]*-\(ar\|ranlib\)\b/\1/g' {} +
