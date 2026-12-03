package flywheel

import (
	"Backend/internal/models"
	"testing"
)

func TestApplyPassedAverages_KeepsUnmeasuredAxes(t *testing.T) {
	profile := &models.CompanyWeightProfile{
		TechnicalOrientation:  55,
		TeamworkOrientation:   40,
		CreativityOrientation: 33,
	}
	applyPassedAverages(profile, map[string]float64{
		"技術志向": 81.4,
	})
	if profile.TechnicalOrientation != 81 {
		t.Fatalf("TechnicalOrientation = %d, want 81", profile.TechnicalOrientation)
	}
	if profile.TeamworkOrientation != 40 || profile.CreativityOrientation != 33 {
		t.Fatalf("未計測の軸が上書きされた: %+v", profile)
	}
}
