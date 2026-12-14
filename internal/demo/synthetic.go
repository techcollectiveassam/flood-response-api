package demo

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/google/uuid"
)

type AreaSeed struct {
	Key          string
	District     string
	RefID        uuid.UUID
	ID           int64
	Hectares     float64
	Severity     string
	Verification string
	CreatedAt    time.Time
	VerifiedAt   *time.Time
	Points       []Point
}

type LocationPayload struct {
	Source      string   `json:"source"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
}

type ReportSeed struct {
	RefID          uuid.UUID
	AreaIndex      int
	Description    string
	Severity       string
	ReporterName   string
	ReporterMobile string
	Location       LocationPayload
	CreatedAt      time.Time
}

type SOSSeed struct {
	TrackingID     uuid.UUID
	AreaIndex      int
	Location       Point
	ReporterMobile string
	Message        string
	Status         string
	ReportCount    int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ReliefSeed struct {
	RefID         uuid.UUID
	AreaIndex     int
	CategoryCode  string
	Description   string
	Urgency       string
	Status        string
	PeopleCount   int
	Location      Point
	Address       string
	ContactMobile string
	RequesterName string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type SyntheticPlan struct {
	Reports      []ReportSeed
	SOS          []SOSSeed
	Relief       []ReliefSeed
	ReportCounts []int
}

var (
	reporterNames = []string{
		"Anjali Das", "Rupam Nath", "Mridul Bora", "Pallabi Saikia",
		"Imran Ahmed", "Junmoni Gogoi", "Dhruba Kalita", "Suman Roy",
		"Nabanita Deka", "Bikash Sharma", "Farhana Begum", "Pranjal Baruah",
		"Kavita Devi", "Rakesh Talukdar", "Mousumi Hazarika", "Sanjib Payeng",
	}

	sosMessages = []string{
		"Family of five stranded on a rooftop near the embankment; water is still rising.",
		"Elderly woman needs medical evacuation and the nearest road is submerged.",
		"Village has been cut off since last night; drinking water and food are running out.",
		"Our boat engine failed while evacuating livestock and we cannot reach the main road.",
		"Pregnant woman needs transport to the district hospital before nightfall.",
		"Several families are sheltering in a school building with no clean water.",
		"Cattle and household goods are trapped; need a country boat and volunteers.",
		"Embankment breach near the village; please alert the relief camp coordinator.",
		"Two children were separated from their family while crossing the flooded path.",
		"Power and mobile signal are weak; we are on the roof of the panchayat office.",
	}

	reportDescriptions = []string{
		"Water entered homes and agricultural land around %s.",
		"Road link to %s is under water; residents are moving to higher ground.",
		"Flood water is above the embankment near %s and still rising slowly.",
		"Several households near %s have moved to a school relief camp.",
		"Standing water is visible across paddy fields around %s.",
		"A culvert near %s is submerged and small vehicles cannot pass.",
	}

	reliefDescriptions = map[string]string{
		"food":    "Dry food packets are needed for families whose kitchens are under water.",
		"water":   "Drinking water is needed because hand pumps and tube wells are contaminated.",
		"medical": "Basic medicines and insulin are needed for elderly residents at the camp.",
		"shelter": "Tarpaulins, blankets and mosquito nets are needed for families in the camp.",
		"boat":    "A community boat is needed to reach stranded hamlets and move supplies.",
		"other":   "Sanitation supplies, soap and hygiene kits are needed at the relief camp.",
	}
)

func BuildSyntheticPlan(dataset *Dataset, areas []AreaSeed) (*SyntheticPlan, error) {
	if len(areas) == 0 {
		return nil, fmt.Errorf("cannot generate synthetic data without affected areas")
	}
	for _, area := range areas {
		if len(area.Points) == 0 {
			return nil, fmt.Errorf("affected area %q has no sampled points", area.District)
		}
	}

	manifest := dataset.Manifest
	generation := manifest.Generation
	endsAt := dataset.EndsAt()
	rng := rand.New(rand.NewSource(generation.Seed))

	plan := &SyntheticPlan{
		ReportCounts: make([]int, len(areas)),
	}

	mobileCounter := 1
	for areaIndex, area := range areas {
		place := dataset.PlaceForDistrict(area.District)
		reportCount := randomBetween(rng, generation.ReportsPerAreaMin, generation.ReportsPerAreaMax)
		plan.ReportCounts[areaIndex] = reportCount

		for reportIndex := 0; reportIndex < reportCount; reportIndex++ {
			point := area.Points[rng.Intn(len(area.Points))]
			source := "gps"
			if rng.Intn(4) == 0 {
				source = "place_search"
			}
			severity := area.Severity
			if rng.Intn(5) == 0 {
				severity = lowerSeverity(severity)
			}
			latitude, longitude := point.Lat, point.Lon
			plan.Reports = append(plan.Reports, ReportSeed{
				RefID:          DemoID(manifest.Key, "affected_area_report", fmt.Sprintf("%s/%d", area.Key, reportIndex)),
				AreaIndex:      areaIndex,
				Description:    "[DEMO] " + fmt.Sprintf(reportDescriptions[rng.Intn(len(reportDescriptions))], place.Name),
				Severity:       severity,
				ReporterName:   reporterNames[rng.Intn(len(reporterNames))],
				ReporterMobile: fakeMobile(mobileCounter),
				Location: LocationPayload{
					Source:    source,
					Name:      place.Name,
					Latitude:  &latitude,
					Longitude: &longitude,
				},
				CreatedAt: randomTimeBetween(rng, area.CreatedAt, endsAt),
			})
			mobileCounter++
		}
	}

	sosCount := randomBetween(rng, generation.SOSMin, generation.SOSMax)
	sosStatuses := []string{"reported", "active", "reported", "resolved", "reported", "cancelled"}
	for i := 0; i < sosCount; i++ {
		areaIndex := i % len(areas)
		area := areas[areaIndex]
		point := area.Points[rng.Intn(len(area.Points))]
		createdAt := randomTimeBetween(rng, area.CreatedAt, endsAt)
		updatedAt := createdAt.Add(randomDuration(rng, time.Hour, 48*time.Hour))
		if updatedAt.After(endsAt) {
			updatedAt = endsAt
		}
		plan.SOS = append(plan.SOS, SOSSeed{
			TrackingID:     DemoID(manifest.Key, "sos_request", fmt.Sprintf("%s/%d", area.Key, i)),
			AreaIndex:      areaIndex,
			Location:       point,
			ReporterMobile: fakeMobile(mobileCounter),
			Message:        "[DEMO] " + sosMessages[i%len(sosMessages)],
			Status:         sosStatuses[i%len(sosStatuses)],
			ReportCount:    1 + rng.Intn(6),
			CreatedAt:      createdAt,
			UpdatedAt:      updatedAt,
		})
		mobileCounter++
	}

	reliefCount := randomBetween(rng, generation.ReliefRequestsMin, generation.ReliefRequestsMax)
	categoryCodes := []string{"food", "water", "medical", "shelter", "boat", "other"}
	urgencies := []string{"low", "medium", "high"}
	reliefStatuses := []string{"pending", "acknowledged", "in_progress", "resolved", "rejected", "closed"}
	for i := 0; i < reliefCount; i++ {
		areaIndex := i % len(areas)
		area := areas[areaIndex]
		place := dataset.PlaceForDistrict(area.District)
		point := area.Points[rng.Intn(len(area.Points))]
		categoryCode := categoryCodes[i%len(categoryCodes)]
		createdAt := randomTimeBetween(rng, area.CreatedAt, endsAt)
		updatedAt := createdAt.Add(randomDuration(rng, time.Hour, 72*time.Hour))
		if updatedAt.After(endsAt) {
			updatedAt = endsAt
		}
		address := fmt.Sprintf("Ward %d, near %s, %s, Assam", 1+rng.Intn(12), place.Name, area.District)
		plan.Relief = append(plan.Relief, ReliefSeed{
			RefID:         DemoID(manifest.Key, "relief_request", fmt.Sprintf("%s/%d", area.Key, i)),
			AreaIndex:     areaIndex,
			CategoryCode:  categoryCode,
			Description:   "[DEMO] " + reliefDescriptions[categoryCode],
			Urgency:       urgencies[i%len(urgencies)],
			Status:        reliefStatuses[i%len(reliefStatuses)],
			PeopleCount:   1 + rng.Intn(12),
			Location:      point,
			Address:       address,
			ContactMobile: fakeMobile(mobileCounter),
			RequesterName: reporterNames[rng.Intn(len(reporterNames))],
			CreatedAt:     createdAt,
			UpdatedAt:     updatedAt,
		})
		mobileCounter++
	}

	return plan, nil
}

func randomBetween(rng *rand.Rand, min, max int) int {
	if max <= min {
		return min
	}
	return min + rng.Intn(max-min+1)
}

func randomDuration(rng *rand.Rand, min, max time.Duration) time.Duration {
	if max <= min {
		return min
	}
	return min + time.Duration(rng.Int63n(int64(max-min)))
}

func randomTimeBetween(rng *rand.Rand, start, end time.Time) time.Time {
	if !end.After(start) {
		return start
	}
	return start.Add(time.Duration(rng.Int63n(int64(end.Sub(start)))))
}

func fakeMobile(counter int) string {
	if counter < 1 {
		counter = 1
	}
	return fmt.Sprintf("12345 %05d", (counter-1)%99999+1)
}

func lowerSeverity(severity string) string {
	switch severity {
	case "critical":
		return "high"
	case "high":
		return "medium"
	case "medium":
		return "low"
	default:
		return severity
	}
}
