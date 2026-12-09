package monitoring

import "testing"

func TestParseTemperatureValue(t *testing.T) {
	for _, tc := range []struct {
		input   string
		want    float64
		invalid bool
	}{
		{input: "76 C", want: 76},
		{input: "76.30 C", want: 76.30},
		{input: "86.53 C", want: 86.53},
		{input: " N/A ", invalid: true},
		{input: "-0.25 C", invalid: true},
		{input: "NaN", invalid: true},
		{input: "+Inf", invalid: true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := parseTemperatureValue(tc.input)
			if got != tc.want || (err != nil) != tc.invalid {
				t.Fatalf("got (%g, %v), want (%g, invalid=%v)", got, err, tc.want, tc.invalid)
			}
		})
	}
}

func TestNvidiaSMICSVParsing(t *testing.T) {
	csv := []byte("NVIDIA GeForce RTX 4090, 24564, 2048, 35, 52\r\nNVIDIA, Tesla T4, 15360, [Not Supported], [N/A], N/A\r\n")
	smi := &NvidiaSMI{data: csv}

	models, err := smi.GatherModel()
	if err != nil || len(models) != 2 || models[0] != "NVIDIA GeForce RTX 4090" || models[1] != "NVIDIA, Tesla T4" {
		t.Fatalf("GatherModel = (%v, %v)", models, err)
	}

	usages, err := smi.GatherUsage()
	if err != nil || len(usages) != 2 || usages[0] != 35 || usages[1] != 0 {
		t.Fatalf("GatherUsage = (%v, %v)", usages, err)
	}

	infos, err := smi.GatherDetailedInfo()
	if err != nil || len(infos) != 2 {
		t.Fatalf("GatherDetailedInfo = (%v, %v)", infos, err)
	}
	if infos[0].MemoryTotal != 24564*1024*1024 || infos[0].MemoryUsed != 2048*1024*1024 || infos[0].Temperature != 52 {
		t.Fatalf("unexpected GPU 0 info: %+v", infos[0])
	}
	if infos[1].MemoryTotal != 15360*1024*1024 || infos[1].MemoryUsed != 0 || infos[1].Utilization != 0 || infos[1].Temperature != 0 {
		t.Fatalf("unexpected GPU 1 fallback info: %+v", infos[1])
	}

	if _, err := (&NvidiaSMI{data: []byte("   \n")}).GatherDetailedInfo(); err == nil {
		t.Fatal("expected error for empty output")
	}
	if _, err := (&NvidiaSMI{data: []byte("bad, line")}).GatherDetailedInfo(); err == nil {
		t.Fatal("expected error for malformed csv line")
	}
}
