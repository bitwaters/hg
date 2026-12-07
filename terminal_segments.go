package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type publicationSegment struct {
	name    string
	seconds float64
}

// Keep one closed fragment unpublished until its successor is known. This lets
// a tiny final moof/mdat be joined to that fragment without mutating public bytes.
// Concatenated fMP4 fragments preserve every sample and its original timestamps.
func terminalPublication(stage, playlist string) (string, map[string][]byte, error) {
	lines := strings.Split(playlist, "\n")
	header := []string{}
	parts := []publicationSegment{}
	complete := strings.Contains(playlist, "#EXT-X-ENDLIST")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "#EXTINF:") {
			n, err := strconv.ParseFloat(strings.Split(strings.TrimPrefix(line, "#EXTINF:"), ",")[0], 64)
			if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) || i+1 >= len(lines) {
				return "", nil, errors.New("无效分段时长")
			}
			i++
			name := strings.TrimSpace(lines[i])
			if !segmentName.MatchString(name) || !strings.HasSuffix(name, ".m4s") {
				return "", nil, errors.New("无效分段文件")
			}
			parts = append(parts, publicationSegment{name, n})
		} else if len(parts) == 0 && line != "" && line != "#EXT-X-ENDLIST" {
			header = append(header, line)
		}
	}
	merged := map[string][]byte{}
	if !complete {
		if len(parts) < 2 {
			return "", merged, nil
		}
		keep := len(parts) - 1
		if parts[len(parts)-1].seconds < .25 && keep > 0 {
			keep--
		}
		parts = parts[:keep]
	} else if len(parts) > 1 && parts[len(parts)-1].seconds < .25 {
		previous, last := parts[len(parts)-2], parts[len(parts)-1]
		a, err := os.ReadFile(filepath.Join(stage, previous.name))
		if err != nil {
			return "", nil, err
		}
		b, err := os.ReadFile(filepath.Join(stage, last.name))
		if err != nil {
			return "", nil, err
		}
		if int64(len(a))+int64(len(b)) > maxPackageBytes {
			return "", nil, errors.New("尾分段超出包容量")
		}
		merged[previous.name] = append(a, b...)
		parts[len(parts)-2].seconds += last.seconds
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return "", merged, nil
	}
	longest := 0.0
	for _, p := range parts {
		longest = math.Max(longest, p.seconds)
	}
	for i, line := range header {
		if strings.HasPrefix(line, "#EXT-X-TARGETDURATION:") {
			header[i] = fmt.Sprintf("#EXT-X-TARGETDURATION:%d", int(math.Ceil(longest)))
		}
	}
	var out strings.Builder
	out.WriteString(strings.Join(header, "\n"))
	out.WriteByte('\n')
	for _, p := range parts {
		fmt.Fprintf(&out, "#EXTINF:%.6f,\n%s\n", p.seconds, p.name)
	}
	if complete {
		out.WriteString("#EXT-X-ENDLIST\n")
	}
	return out.String(), merged, nil
}
