package missiongen

import (
	"fmt"
	"math"
	"strings"
)

// terrain is one DCS map's Transverse Mercator parameters. The values are the
// same ones pydcs and dcs-web-editor use; x is northing and y is easting in a
// .miz mission file.
type terrain struct {
	Name            string
	CentralMeridian float64
	FalseEasting    float64
	FalseNorthing   float64
}

var terrains = []terrain{
	{Name: "Caucasus", CentralMeridian: 33, FalseEasting: -99517, FalseNorthing: -4998115},
	{Name: "Nevada", CentralMeridian: -117, FalseEasting: -193996.81, FalseNorthing: -4410028.064},
	{Name: "PersianGulf", CentralMeridian: 57, FalseEasting: 75756, FalseNorthing: -2894933},
	{Name: "Normandy", CentralMeridian: -3, FalseEasting: -195526, FalseNorthing: -5484813},
	{Name: "TheChannel", CentralMeridian: 3, FalseEasting: 99376, FalseNorthing: -5636889},
	{Name: "Syria", CentralMeridian: 39, FalseEasting: 282801, FalseNorthing: -3879866},
	{Name: "MarianaIslands", CentralMeridian: 147, FalseEasting: 238418, FalseNorthing: -1491840},
	{Name: "SouthAtlantic", CentralMeridian: -57, FalseEasting: 147640, FalseNorthing: 5815417},
	{Name: "Sinai", CentralMeridian: 33, FalseEasting: 169222, FalseNorthing: -3325313},
	{Name: "Kola", CentralMeridian: 21, FalseEasting: -62702, FalseNorthing: -7543625},
	{Name: "Afghanistan", CentralMeridian: 63, FalseEasting: -300150, FalseNorthing: -3759657},
	{Name: "Iraq", CentralMeridian: 45, FalseEasting: 72290, FalseNorthing: -3680057},
	{Name: "GermanyCW", CentralMeridian: 21, FalseEasting: 35427.62, FalseNorthing: -6061633.13},
}

const (
	wgs84SemiMajorAxis  = 6378137.0
	wgs84Flattening     = 1.0 / 298.257223563
	wgs84ScaleFactor    = 0.9996
	radiansPerDegree    = math.Pi / 180
	earthSemiMinorAxis  = wgs84SemiMajorAxis * (1 - wgs84Flattening)
	wgs84EccentricitySq = (wgs84SemiMajorAxis*wgs84SemiMajorAxis - earthSemiMinorAxis*earthSemiMinorAxis) / (wgs84SemiMajorAxis * wgs84SemiMajorAxis)
	wgs84SecondEccSq    = (wgs84SemiMajorAxis*wgs84SemiMajorAxis - earthSemiMinorAxis*earthSemiMinorAxis) / (earthSemiMinorAxis * earthSemiMinorAxis)
)

// SupportedTheatres lists the terrains this build can project.
func SupportedTheatres() []string {
	out := make([]string, 0, len(terrains))
	for _, t := range terrains {
		out = append(out, t.Name)
	}
	return out
}

func findTerrain(theatre string) (terrain, bool) {
	for _, t := range terrains {
		if strings.EqualFold(t.Name, strings.TrimSpace(theatre)) {
			return t, true
		}
	}
	return terrain{}, false
}

// ToMission converts WGS84 degrees to DCS .miz x/y coordinates. x is northing
// and y easting, matching the mission file's unit placement fields.
func ToMission(theatre string, lat, lng float64) (x, y float64, err error) {
	t, ok := findTerrain(theatre)
	if !ok {
		return 0, 0, fmt.Errorf("unsupported theatre %q (supported: %s)", theatre, strings.Join(SupportedTheatres(), ", "))
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return 0, 0, fmt.Errorf("coordinates out of range: %v, %v", lat, lng)
	}
	easting, northing := project(t, lng, lat)
	return northing, easting, nil
}

func project(t terrain, lonDeg, latDeg float64) (easting, northing float64) {
	lon := lonDeg * radiansPerDegree
	lat := latDeg * radiansPerDegree
	cm := t.CentralMeridian * radiansPerDegree

	e2 := wgs84EccentricitySq
	ep2 := wgs84SecondEccSq
	a := wgs84SemiMajorAxis
	k0 := wgs84ScaleFactor

	n := a / math.Sqrt(1-e2*math.Sin(lat)*math.Sin(lat))
	tt := math.Tan(lat) * math.Tan(lat)
	c := ep2 * math.Cos(lat) * math.Cos(lat)
	aTerm := (lon - cm) * math.Cos(lat)

	a2 := aTerm * aTerm
	a3 := a2 * aTerm
	a4 := a3 * aTerm
	a5 := a4 * aTerm
	a6 := a5 * aTerm

	easting = k0 * n * (aTerm +
		(1-tt+c)*a3/6 +
		(5-18*tt+tt*tt+72*c-58*ep2)*a5/120)
	northing = k0 * ((meridionalArc(lat) - meridionalArc(0)) +
		n*math.Tan(lat)*(a2/2+
			(5-tt+9*c+4*c*c)*a4/24+
			(61-58*tt+tt*tt+600*c-330*ep2)*a6/720))
	return easting + t.FalseEasting, northing + t.FalseNorthing
}

func meridionalArc(lat float64) float64 {
	e2 := wgs84EccentricitySq
	e4 := e2 * e2
	e6 := e4 * e2
	a0 := 1 - e2/4 - 3*e4/64 - 5*e6/256
	a2 := 3.0 / 8.0 * (e2 + e4/4 + 15*e6/128)
	a4 := 15.0 / 256.0 * (e4 + 3*e6/4)
	a6 := 35 * e6 / 3072
	return wgs84SemiMajorAxis * (a0*lat -
		a2*math.Sin(2*lat) +
		a4*math.Sin(4*lat) -
		a6*math.Sin(6*lat))
}

// BearingRadians returns the initial great-circle bearing from one point to
// another, in DCS heading radians (clockwise from north).
func BearingRadians(lat1, lng1, lat2, lng2 float64) float64 {
	p1 := lat1 * radiansPerDegree
	p2 := lat2 * radiansPerDegree
	dl := (lng2 - lng1) * radiansPerDegree
	y := math.Sin(dl) * math.Cos(p2)
	x := math.Cos(p1)*math.Sin(p2) - math.Sin(p1)*math.Cos(p2)*math.Cos(dl)
	bearing := math.Atan2(y, x)
	if bearing < 0 {
		bearing += 2 * math.Pi
	}
	return bearing
}

// DistanceM is the great-circle distance in metres.
func DistanceM(lat1, lng1, lat2, lng2 float64) float64 {
	p1 := lat1 * radiansPerDegree
	p2 := lat2 * radiansPerDegree
	dp := (lat2 - lat1) * radiansPerDegree
	dl := (lng2 - lng1) * radiansPerDegree
	h := math.Sin(dp/2)*math.Sin(dp/2) +
		math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * wgs84SemiMajorAxis * math.Asin(math.Min(1, math.Sqrt(h)))
}

// FormatCoord is used in briefings.
func FormatCoord(lat, lng float64) string {
	return fmt.Sprintf("%.4f, %.4f", lat, lng)
}
