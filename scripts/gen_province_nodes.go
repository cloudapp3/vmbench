//go:build ignore

// gen_province_nodes refreshes bench/netio/provinces_cn.json from the
// MIT-licensed upstream datasets:
//   - https://github.com/spiritLHLS/icmp_targets
//   - https://github.com/spiritLHLS/speedtest.cn-CN-ID
//
// Usage:
//
//	go run scripts/gen_province_nodes.go [-out bench/netio/provinces_cn.json]
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type provinceMeta struct {
	Code   string
	Short  string
	Full   string
	NameEN string
}

var provinces = []provinceMeta{
	{"BJ", "北京", "北京市", "Beijing"},
	{"TJ", "天津", "天津市", "Tianjin"},
	{"HE", "河北", "河北省", "Hebei"},
	{"SX", "山西", "山西省", "Shanxi"},
	{"NM", "内蒙古", "内蒙古自治区", "Inner Mongolia"},
	{"LN", "辽宁", "辽宁省", "Liaoning"},
	{"JL", "吉林", "吉林省", "Jilin"},
	{"HL", "黑龙江", "黑龙江省", "Heilongjiang"},
	{"SH", "上海", "上海市", "Shanghai"},
	{"JS", "江苏", "江苏省", "Jiangsu"},
	{"ZJ", "浙江", "浙江省", "Zhejiang"},
	{"AH", "安徽", "安徽省", "Anhui"},
	{"FJ", "福建", "福建省", "Fujian"},
	{"JX", "江西", "江西省", "Jiangxi"},
	{"SD", "山东", "山东省", "Shandong"},
	{"HA", "河南", "河南省", "Henan"},
	{"HB", "湖北", "湖北省", "Hubei"},
	{"HU", "湖南", "湖南省", "Hunan"},
	{"GD", "广东", "广东省", "Guangdong"},
	{"GX", "广西", "广西壮族自治区", "Guangxi"},
	{"HI", "海南", "海南省", "Hainan"},
	{"CQ", "重庆", "重庆市", "Chongqing"},
	{"SC", "四川", "四川省", "Sichuan"},
	{"GZ", "贵州", "贵州省", "Guizhou"},
	{"YN", "云南", "云南省", "Yunnan"},
	{"XZ", "西藏", "西藏自治区", "Tibet"},
	{"SN", "陕西", "陕西省", "Shaanxi"},
	{"GS", "甘肃", "甘肃省", "Gansu"},
	{"QH", "青海", "青海省", "Qinghai"},
	{"NX", "宁夏", "宁夏回族自治区", "Ningxia"},
	{"XJ", "新疆", "新疆维吾尔自治区", "Xinjiang"},
}

type icmpRow struct {
	Province  string `json:"province"`
	ISPCode   string `json:"isp_code"`
	IPVersion string `json:"ip_version"`
	IPs       string `json:"ips"`
}

func fetchBytes(url string) ([]byte, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "vmbench-gen-province-nodes/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

func main() {
	out := flag.String("out", "bench/netio/provinces_cn.json", "output JSON file path")
	flag.Parse()

	icmpBytes, err := fetchBytes("https://raw.githubusercontent.com/spiritLHLS/icmp_targets/main/nodes.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "fetch icmp_targets: %v\n", err)
		os.Exit(1)
	}
	var rawICMP []icmpRow
	if err := json.Unmarshal(icmpBytes, &rawICMP); err != nil {
		fmt.Fprintf(os.Stderr, "decode icmp_targets: %v\n", err)
		os.Exit(1)
	}

	cnCSVBytes, err := fetchBytes("https://raw.githubusercontent.com/spiritLHLS/speedtest.cn-CN-ID/main/CN.csv")
	if err != nil {
		fmt.Fprintf(os.Stderr, "fetch CN.csv: %v\n", err)
		os.Exit(1)
	}
	reader := csv.NewReader(strings.NewReader(string(cnCSVBytes)))
	records, _ := reader.ReadAll()
	tcpByKey := map[string][]string{}
	if len(records) > 1 {
		hdr := map[string]int{}
		for i, col := range records[0] {
			hdr[col] = i
		}
		opMap := map[string]string{"电信": "ct", "联通": "cu", "移动": "cm"}
		for _, rec := range records[1:] {
			if rec[hdr["active"]] != "1" {
				continue
			}
			prov := strings.TrimSpace(rec[hdr["province"]])
			op := opMap[strings.TrimSpace(rec[hdr["operator"]])]
			host := strings.TrimSpace(rec[hdr["host"]])
			if prov == "" || op == "" || host == "" {
				continue
			}
			for _, pm := range provinces {
				if strings.Contains(prov, pm.Short) {
					key := pm.Code + ":" + op
					if len(tcpByKey[key]) < 2 {
						tcpByKey[key] = append(tcpByKey[key], host)
					}
				}
			}
		}
	}

	icmpByKey := map[string][]string{}
	for _, item := range rawICMP {
		key := strings.TrimSpace(item.Province) + ":" + strings.ToLower(item.ISPCode) + ":" + strings.ToLower(item.IPVersion)
		for _, ip := range strings.Split(item.IPs, ",") {
			ip = strings.TrimSpace(ip)
			if ip != "" {
				icmpByKey[key] = append(icmpByKey[key], ip)
			}
		}
	}

	outProvs := make([]map[string]any, 0, len(provinces))
	for _, pm := range provinces {
		carriers := map[string]any{}
		for _, isp := range []string{"ct", "cu", "cm"} {
			carriers[isp] = map[string]any{
				"tcp_v4": tcpByKey[pm.Code+":"+isp],
				"ips_v4": icmpByKey[pm.Full+":"+isp+":v4"],
				"ips_v6": icmpByKey[pm.Full+":"+isp+":v6"],
			}
		}
		outProvs = append(outProvs, map[string]any{
			"code":         pm.Code,
			"name_zh":      pm.Short,
			"full_name_zh": pm.Full,
			"name_en":      pm.NameEN,
			"carriers":     carriers,
		})
	}

	doc := map[string]any{
		"schema_version": 1,
		"revision":       time.Now().UTC().Format("2006-01-02") + ".1",
		"source":         "spiritLHLS/icmp_targets (MIT) + spiritLHLS/speedtest.cn-CN-ID (MIT) + nxtrace",
		"payload_bytes":  1360,
		"provinces":      outProvs,
	}
	encoded, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(*out, append(encoded, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", *out, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d provinces to %s\n", len(outProvs), *out)
}
