#!/usr/bin/env bash
#
# bond-tool 发布打包脚本。
#
# 产物：dist/bond-tool-<版本>-linux-<架构>.tar.gz 与 dist/SHA256SUMS
# 包内：可执行文件、README.md、LICENSE、docs/、examples/
#
# 用法：
#   bash scripts/release.sh [选项]
#   make release
#
set -euo pipefail

APP_NAME="bond-tool"
VERSION_PKG="bond-tool/internal/version"
GOOS_TARGET="${GOOS_TARGET:-linux}"
GOARCH_TARGET="${GOARCH_TARGET:-amd64}"
DIST="${DIST:-dist}"
GO_BIN="${GO_BIN:-go}"

VERSION_FLAG=""
DRY_RUN=0
KEEP_STAGING=0

STAGE=""
ARCHIVE=""
CHECKSUMS=""

# ---------- 输出 ----------

log_step() {
	printf '\n\033[36m==> %s\033[0m\n' "$*"
}

log_info() {
	printf '    %s\n' "$*"
}

die() {
	printf '\n\033[31m错误：%s\033[0m\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
用法：bash scripts/release.sh [选项]

选项：
  -v, --version <版本>   指定版本号，如 v2.1.0（默认读取 git tag）
  -o, --out <目录>       产物输出目录，默认 dist
      --dry-run          只打印将执行的操作，不创建任何文件
      --keep-staging     打包成功后保留 staging 目录
  -h, --help             打印本帮助

环境变量：
  GO_BIN                 指定 go 可执行文件，默认 go
  GOOS_TARGET/GOARCH_TARGET  目标平台，默认 linux/amd64
  DIST                   同 --out

版本号规则：
  二进制内版本不带 v，包名带 v。优先级：
  --version > 精确 tag(+dirty) > git describe > 源码默认值。
EOF
}

# ---------- 参数 ----------

while [ $# -gt 0 ]; do
	case "$1" in
	-v | --version)
		[ $# -ge 2 ] || die "--version 缺少参数"
		VERSION_FLAG="$2"
		shift 2
		;;
	-o | --out)
		[ $# -ge 2 ] || die "--out 缺少参数"
		DIST="$2"
		shift 2
		;;
	--dry-run)
		DRY_RUN=1
		shift
		;;
	--keep-staging)
		KEEP_STAGING=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		printf '未知参数：%s\n\n' "$1" >&2
		usage >&2
		exit 2
		;;
	esac
done

# ---------- 定位仓库 ----------

SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(git -C "$SCRIPT_DIR" rev-parse --show-toplevel 2>/dev/null || true)
if [ -z "$REPO_ROOT" ]; then
	REPO_ROOT=$(cd -- "$SCRIPT_DIR/.." && pwd)
fi
cd "$REPO_ROOT"

# ---------- 版本解析 ----------

# source_version 从 version.go 读取默认值。
source_version() {
	sed -n 's/^var Version = "\(.*\)"$/\1/p' internal/version/version.go 2>/dev/null | head -n 1
}

resolve_version() {
	if [ -n "$VERSION_FLAG" ]; then
		printf '%s' "$VERSION_FLAG"
		return
	fi
	if [ -n "${VERSION:-}" ]; then
		printf '%s' "$VERSION"
		return
	fi

	if command -v git >/dev/null 2>&1 && git rev-parse --git-dir >/dev/null 2>&1; then
		local exact desc sha dirty
		exact=$(git describe --tags --exact-match 2>/dev/null || true)
		dirty=""
		if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
			dirty="-dirty"
		fi
		if [ -n "$exact" ]; then
			printf '%s%s' "$exact" "$dirty"
			return
		fi
		# 不带 --always：仓库没有任何 tag 时这里会失败，从而走下面的 dev 分支，
		# 避免把裸 sha 当成版本号加 v 前缀。
		desc=$(git describe --tags --dirty 2>/dev/null || true)
		if [ -n "$desc" ]; then
			printf '%s' "$desc"
			return
		fi
		sha=$(git rev-parse --short=7 HEAD 2>/dev/null || true)
		if [ -n "$sha" ]; then
			printf 'v0.0.0-dev+g%s%s' "$sha" "$dirty"
			return
		fi
	fi

	local fallback
	fallback=$(source_version)
	[ -n "$fallback" ] || fallback="0.0.0-dev"
	printf '%s' "$fallback"
}

VERSION_TAG=$(resolve_version)
case "$VERSION_TAG" in
v*) ;;
*) VERSION_TAG="v$VERSION_TAG" ;;
esac
BIN_VERSION="${VERSION_TAG#v}"

PKG_NAME="${APP_NAME}-${VERSION_TAG}-${GOOS_TARGET}-${GOARCH_TARGET}"
STAGE="$DIST/stage/$PKG_NAME"
ARCHIVE="$DIST/$PKG_NAME.tar.gz"
CHECKSUMS="$DIST/SHA256SUMS"

# ---------- 必需文件 ----------

REQUIRED_FILES=(
	README.md
	LICENSE
	docs/doc.md
	docs/troubleshooting.md
	docs/examples/ifcfg-bond0
	docs/examples/ifcfg-enp1s0
	docs/examples/60-bond-bond0.yaml
)

check_required_files() {
	local missing=()
	local f
	for f in "${REQUIRED_FILES[@]}"; do
		[ -f "$f" ] || missing+=("$f")
	done
	if [ ${#missing[@]} -gt 0 ]; then
		printf '缺少必需文件：\n' >&2
		printf '  %s\n' "${missing[@]}" >&2
		die "请补齐后再打包"
	fi
}

# ---------- dry-run ----------

if [ "$DRY_RUN" -eq 1 ]; then
	log_step "打包计划（dry-run，不会写入任何文件）"
	log_info "仓库根目录：$REPO_ROOT"
	log_info "版本：$BIN_VERSION（包名使用 $VERSION_TAG）"
	log_info "目标平台：$GOOS_TARGET/$GOARCH_TARGET"
	log_info "产物：$ARCHIVE"
	log_info "校验：$CHECKSUMS"
	log_info "包内目录：$PKG_NAME/"
	log_info "包内文件："
	log_info "  bond-tool（0755）"
	for f in "${REQUIRED_FILES[@]}"; do
		log_info "  $f"
	done
	log_info "编译命令："
	log_info "  CGO_ENABLED=0 GOOS=$GOOS_TARGET GOARCH=$GOARCH_TARGET \\"
	log_info "    $GO_BIN build -trimpath -ldflags \"-s -w -X ${VERSION_PKG}.Version=${BIN_VERSION}\" \\"
	log_info "    -o $STAGE/$APP_NAME ."
	log_info "归档命令："
	log_info "  tar -czf $ARCHIVE -C $DIST/stage $PKG_NAME"
	printf '\n'
	exit 0
fi

# ---------- 工具与前置检查 ----------

log_step "检查环境"

command -v "$GO_BIN" >/dev/null 2>&1 || die "找不到 go 命令（可用 GO_BIN 指定路径）"
command -v tar >/dev/null 2>&1 || die "找不到 tar 命令"

HASH_TOOL=""
if command -v sha256sum >/dev/null 2>&1; then
	HASH_TOOL="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
	HASH_TOOL="shasum"
else
	die "找不到 sha256sum 或 shasum"
fi

log_info "go：$(command -v "$GO_BIN")"
log_info "tar：$(command -v tar)"
log_info "校验工具：$HASH_TOOL"

check_required_files

if git rev-parse --git-dir >/dev/null 2>&1; then
	if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
		log_info "提示：工作区有未提交改动，版本号标记为 -dirty"
	fi
fi

# ---------- 组装 ----------

log_step "准备 staging 目录"
rm -rf "$STAGE"
mkdir -p "$STAGE/docs" "$STAGE/examples"
cp README.md LICENSE "$STAGE/"
cp docs/doc.md docs/troubleshooting.md "$STAGE/docs/"
cp docs/examples/ifcfg-bond0 docs/examples/ifcfg-enp1s0 docs/examples/60-bond-bond0.yaml "$STAGE/examples/"
chmod 0644 "$STAGE/README.md" "$STAGE/LICENSE"
chmod 0644 "$STAGE"/docs/* "$STAGE"/examples/*
log_info "$STAGE"

log_step "编译 $GOOS_TARGET/$GOARCH_TARGET（版本 $BIN_VERSION）"
CGO_ENABLED=0 GOOS="$GOOS_TARGET" GOARCH="$GOARCH_TARGET" \
	"$GO_BIN" build -trimpath \
	-ldflags "-s -w -X ${VERSION_PKG}.Version=${BIN_VERSION}" \
	-o "$STAGE/$APP_NAME" .
chmod 0755 "$STAGE/$APP_NAME"

# ---------- 归档 ----------

log_step "归档"
SOURCE_DATE_EPOCH=$(git log -1 --format=%ct 2>/dev/null || true)
[ -n "$SOURCE_DATE_EPOCH" ] || SOURCE_DATE_EPOCH=0

rm -f "$ARCHIVE"
TAR_VERSION=$(tar --version 2>/dev/null | head -n 1 || true)
case "$TAR_VERSION" in
*"GNU tar"*)
	tar --sort=name \
		--owner=0 --group=0 --numeric-owner \
		--mtime="@$SOURCE_DATE_EPOCH" \
		-czf "$ARCHIVE" -C "$DIST/stage" "$PKG_NAME"
	log_info "使用 GNU tar 确定性归档（mtime=$SOURCE_DATE_EPOCH）"
	;;
*)
	tar -czf "$ARCHIVE" -C "$DIST/stage" "$PKG_NAME"
	log_info "提示：当前 tar 非 GNU tar，归档不可复现"
	;;
esac

# 校验归档内容。先整体取出清单，避免 grep -q 提前退出导致 tar 收到 SIGPIPE
# 被 pipefail 误判为失败。
ARCHIVE_LIST=$(tar -tzf "$ARCHIVE")
for entry in \
	"$PKG_NAME/$APP_NAME" \
	"$PKG_NAME/README.md" \
	"$PKG_NAME/LICENSE" \
	"$PKG_NAME/docs/doc.md" \
	"$PKG_NAME/docs/troubleshooting.md" \
	"$PKG_NAME/examples/ifcfg-bond0" \
	"$PKG_NAME/examples/ifcfg-enp1s0" \
	"$PKG_NAME/examples/60-bond-bond0.yaml"; do
	case $'\n'"$ARCHIVE_LIST"$'\n' in
	*$'\n'"$entry"$'\n'*) ;;
	*) die "归档缺少 $entry" ;;
	esac
done
if grep -qE '(^|/)(dist|\.git|\.codebuddy|\.idea)(/|$)' <<<"$ARCHIVE_LIST"; then
	die "归档包含不应发布的目录"
fi

# ---------- 校验和 ----------

log_step "生成校验和"
if [ "$HASH_TOOL" = "sha256sum" ]; then
	ARCHIVE_HASH=$(sha256sum "$ARCHIVE" | awk '{print $1}')
else
	ARCHIVE_HASH=$(shasum -a 256 "$ARCHIVE" | awk '{print $1}')
fi
printf '%s  %s\n' "$ARCHIVE_HASH" "$(basename "$ARCHIVE")" >"$CHECKSUMS"
log_info "$CHECKSUMS"

# ---------- 运行时验证 ----------

log_step "运行时验证"
HOST_OS=$(uname -s 2>/dev/null || echo unknown)
HOST_ARCH=$(uname -m 2>/dev/null || echo unknown)
if [ "$GOOS_TARGET" = "linux" ] && [ "$GOARCH_TARGET" = "amd64" ] &&
	[ "$HOST_OS" = "Linux" ] && { [ "$HOST_ARCH" = "x86_64" ] || [ "$HOST_ARCH" = "amd64" ]; }; then
	ACTUAL_VERSION=$("$STAGE/$APP_NAME" version)
	if [ "$ACTUAL_VERSION" != "$BIN_VERSION" ]; then
		die "版本校验失败：二进制输出 $ACTUAL_VERSION，期望 $BIN_VERSION"
	fi
	log_info "bond-tool version => $ACTUAL_VERSION"
else
	log_info "宿主为 $HOST_OS/$HOST_ARCH，已跳过运行时验证"
fi

# ---------- 清理 staging ----------

if [ "$KEEP_STAGING" -eq 0 ]; then
	rm -rf "$DIST/stage"
fi

# ---------- 摘要 ----------

if command -v du >/dev/null 2>&1; then
	ARCHIVE_SIZE=$(du -h "$ARCHIVE" | awk '{print $1}')
else
	ARCHIVE_SIZE="$(wc -c <"$ARCHIVE" | tr -d ' ') 字节"
fi

log_step "完成"
log_info "产物：$(cd "$(dirname "$ARCHIVE")" && pwd)/$(basename "$ARCHIVE")（$ARCHIVE_SIZE）"
log_info "SHA-256：$ARCHIVE_HASH"
log_info "校验：cd $DIST && $HASH_TOOL -c SHA256SUMS"
log_info "解包：tar -xzf $(basename "$ARCHIVE") && cd $PKG_NAME && sudo ./bond-tool"

if [ "$KEEP_STAGING" -eq 1 ]; then
	log_info "已保留 staging：$STAGE"
fi
printf '\n'
