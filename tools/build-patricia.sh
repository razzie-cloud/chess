#!/usr/bin/env bash
set -euo pipefail
task_dir="${1:?Usage: build-patricia.sh BUILD_DIRECTORY}"
task_tools="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
git clone --depth 1 --branch 5.1 https://github.com/Adam-Kulju/Patricia.git "$task_dir"
test "$(git -C "$task_dir" rev-parse HEAD)" = f1ee4273c6e6068bd6ec0d53ca91c1c391543f85
# Upstream uses CRLF. Apply the same reviewed changes in CI and the image.
sed -i 's/\r$//' "$task_dir/engine/src/human.h" "$task_dir/engine/src/defs.h"
patch --fuzz=0 -d "$task_dir" -p1 < "$task_tools/patricia-stateless.patch"
make -C "$task_dir/engine" CXX=g++ CXXFLAGS='-O3 -march=x86-64-v2 -std=c++20 -ffast-math -pthread'
