package distro

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const centos7Release = `NAME="CentOS Linux"
VERSION="7 (Core)"
ID="centos"
ID_LIKE="rhel fedora"
VERSION_ID="7"
PRETTY_NAME="CentOS Linux 7 (Core)"
`

const ubuntu2004Release = `NAME="Ubuntu"
VERSION="20.04.6 LTS (Focal Fossa)"
ID=ubuntu
ID_LIKE=debian
PRETTY_NAME="Ubuntu 20.04.6 LTS"
VERSION_ID="20.04"
VERSION_CODENAME=focal
`

const ubuntu2204Release = `PRETTY_NAME="Ubuntu 22.04.3 LTS"
NAME="Ubuntu"
VERSION_ID="22.04"
VERSION="22.04.3 LTS (Jammy Jellyfish)"
ID=ubuntu
ID_LIKE=debian
`

const ubuntu2404Release = `PRETTY_NAME="Ubuntu 24.04.3 LTS"
NAME="Ubuntu"
VERSION_ID="24.04"
VERSION="24.04.3 LTS (Noble Numbat)"
ID=ubuntu
ID_LIKE=debian
`

const ubuntu2604Release = `PRETTY_NAME="Ubuntu 26.04 LTS"
NAME="Ubuntu"
VERSION_ID="26.04"
VERSION="26.04 LTS (Resolute Raccoon)"
ID=ubuntu
ID_LIKE=debian
`

const fedora37Release = `NAME="Fedora Linux"
VERSION="37 (Workstation Edition)"
ID=fedora
VERSION_ID=37
`

func TestResolve(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Distro
		wantErr bool
	}{
		{
			name:    "centos 7",
			content: centos7Release,
			want:    Distro{ID: "centos", VersionID: "7", Family: FamilyRHEL, Backend: BackendIfcfg},
		},
		{
			name:    "ubuntu 20.04",
			content: ubuntu2004Release,
			want:    Distro{ID: "ubuntu", VersionID: "20.04", Family: FamilyDebian, Backend: BackendNetplan},
		},
		{
			name:    "ubuntu 22.04",
			content: ubuntu2204Release,
			want:    Distro{ID: "ubuntu", VersionID: "22.04", Family: FamilyDebian, Backend: BackendNetplan},
		},
		{
			name:    "ubuntu 24.04",
			content: ubuntu2404Release,
			want:    Distro{ID: "ubuntu", VersionID: "24.04", Family: FamilyDebian, Backend: BackendNetplan},
		},
		{
			name:    "ubuntu 26.04",
			content: ubuntu2604Release,
			want:    Distro{ID: "ubuntu", VersionID: "26.04", Family: FamilyDebian, Backend: BackendNetplan},
		},
		{
			// 旧实现会因为 VERSION_ID 含 7 而误判为 CentOS 7。
			name:    "fedora 37 拒绝",
			content: fedora37Release,
			wantErr: true,
		},
		{
			name:    "centos 8 拒绝",
			content: "ID=centos\nVERSION_ID=\"8\"\n",
			wantErr: true,
		},
		{
			name:    "ubuntu 25.04 非 LTS 拒绝",
			content: "ID=ubuntu\nVERSION_ID=\"25.04\"\n",
			wantErr: true,
		},
		{
			name:    "ubuntu 23.10 非 LTS 拒绝",
			content: "ID=ubuntu\nVERSION_ID=\"23.10\"\n",
			wantErr: true,
		},
		{
			name:    "缺少 ID 拒绝",
			content: "VERSION_ID=\"7\"\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(ParseOSRelease(tt.content))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("期望返回错误，实际得到 %+v", got)
				}
				if !errors.Is(err, ErrUnsupported) {
					t.Fatalf("期望 ErrUnsupported，实际 %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("非预期错误: %v", err)
			}
			if got.ID != tt.want.ID || got.VersionID != tt.want.VersionID ||
				got.Family != tt.want.Family || got.Backend != tt.want.Backend {
				t.Fatalf("解析结果不符: got %+v want %+v", got, tt.want)
			}
			if !got.Supported() {
				t.Fatalf("受支持的发行版 Supported() 应为 true")
			}
		})
	}
}

func TestParseOSReleaseQuotes(t *testing.T) {
	fields := ParseOSRelease("A=\"x y\"\nB='z'\n# comment\nC=plain\ninvalid\n")
	if fields["A"] != "x y" || fields["B"] != "z" || fields["C"] != "plain" {
		t.Fatalf("引号解析失败: %#v", fields)
	}
	if _, ok := fields["invalid"]; ok {
		t.Fatalf("非法行不应被解析")
	}
}

func TestDetectUsesRoot(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "etc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "os-release"), []byte(ubuntu2204Release), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Detect(root)
	if err != nil {
		t.Fatalf("非预期错误: %v", err)
	}
	if got.Backend != BackendNetplan || got.VersionID != "22.04" {
		t.Fatalf("识别结果不符: %+v", got)
	}
}

func TestDetectMissingFile(t *testing.T) {
	if _, err := Detect(t.TempDir()); err == nil {
		t.Fatal("缺少 os-release 时应返回错误")
	}
}

func TestDisplayName(t *testing.T) {
	d := Distro{ID: "ubuntu", VersionID: "22.04", Backend: BackendNetplan}
	if got := d.DisplayName(); got != "Ubuntu 22.04 (netplan)" {
		t.Fatalf("DisplayName = %q", got)
	}
}

func TestPathsHost(t *testing.T) {
	plain := Paths{}
	if got := plain.Host("/etc/netplan"); got != "/etc/netplan" {
		t.Fatalf("无 Root 时应返回逻辑路径，实际 %q", got)
	}

	rooted := Paths{Root: "/tmp/x"}
	want := filepath.Join("/tmp/x", "etc", "netplan")
	if got := rooted.Host("/etc/netplan"); got != want {
		t.Fatalf("Host = %q, want %q", got, want)
	}
}
