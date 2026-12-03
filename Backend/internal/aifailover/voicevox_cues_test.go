package aifailover

import "testing"

func TestMouthCuesFromAudioQuery(t *testing.T) {
	raw := []byte(`{
		"speedScale": 1,
		"accent_phrases": [{
			"moras": [
				{"text": "ア", "vowel": "a", "vowel_length": 0.1, "consonant_length": 0},
				{"text": "イ", "vowel": "i", "vowel_length": 0.1, "consonant_length": 0}
			]
		}]
	}`)
	cues, err := MouthCuesFromAudioQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 {
		t.Fatalf("len=%d", len(cues))
	}
	if cues[0].Shape != "a" || cues[1].Shape != "i" {
		t.Fatalf("shapes=%v %v", cues[0].Shape, cues[1].Shape)
	}
	if cues[0].EndMs <= cues[0].StartMs {
		t.Fatalf("bad range %#v", cues[0])
	}
}
