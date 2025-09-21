package internal

import (
	"bytes"
	"testing"
	template "text/template"
)

func TestBondIfCfgTemplate(t *testing.T) {
	tpl := `DEVICE={{ .BondName }}
TYPE=Bond
BONDING_MASTER=yes
ONBOOT=yes
BONDING_OPTS="mode=active-backup miimon=100"
NM_CONTROLLED=no
{{ if .UsingStaticIp }}
BOOTPROTO=static
IPADDR={{ .IP }}
PREFIX={{ .PrefixLength }}
DNS1={{ .DNS }}
{{ if ne .Gateway "" }}GATEWAY={{ .Gateway }} {{ end }}
{{ else }}
BOOTPROTO=dhcp
{{ end }}
`
	cfg := bondIfCfg{
		BondName:      "bond0",
		UsingStaticIp: true,
		IP:            "192.168.1.100",
		PrefixLength:  24,
		DNS:           "8.8.8.8",
		Gateway:       "192.168.1.1",
	}
	buf := bytes.NewBufferString("")
	strTpl, err := template.New("cfg").Parse(tpl)
	if err != nil {
		t.Fatal(err)
	}
	err = strTpl.Execute(buf, cfg)
	if err != nil {
		t.Fatal(err)
	}
	result := buf.String()
	t.Log(result)
}
