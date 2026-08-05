package internal

import (
	"log"
	"math"
	"time"

	"github.com/bep/debounce"
	"github.com/gdamore/tcell/v2"
	"github.com/paulmach/orb"
	"github.com/paulmach/orb/planar"
	"github.com/paulmach/orb/project"
)

type Container struct {
	Width  int
	Height int
}

const HEIGHT_RATIO = 0.85

type IndexRadarLayerEvent struct {
	time.Time
}

func (e *IndexRadarLayerEvent) When() time.Time {
	return e.Time
}

func View(stateStr string, logger *log.Logger, showBox bool) {
	logger.Println("starting!")
	defStyle := tcell.StyleDefault.Background(tcell.ColorReset).Foreground(tcell.ColorReset)

	// Initialize screen
	s, err := tcell.NewScreen()
	if err != nil {
		log.Fatalf("%+v", err)
	}
	if err := s.Init(); err != nil {
		log.Fatalf("%+v", err)
	}
	s.SetStyle(defStyle)
	s.EnableMouse()
	s.EnablePaste()
	s.Clear()

	quit := func() {
		maybePanic := recover()
		s.Fini()
		if maybePanic != nil {
			panic(maybePanic)
		}
	}
	defer quit()

	width, height := s.Size()

	fc := ReadGeoJSON("./gz_2010_us_040_00_20m.json")
	geometry := GetFeature(stateStr, fc).Geometry
	var centerState orb.MultiPolygon
	if multiPolygon, ok := geometry.(orb.MultiPolygon); ok {
		centerState = multiPolygon
	} else if polygon, ok := geometry.(orb.Polygon); ok {
		centerState = orb.MultiPolygon{polygon}
	}
	centerStateMerc := project.MultiPolygon(centerState.Clone(), project.WGS84.ToMercator)
	center, _ := planar.CentroidArea(centerStateMerc)

	debounced := debounce.New(500 * time.Millisecond)

	var mapContainer *Container
	if showBox {
		mapContainer = &Container{
			Width:  width - 5,
			Height: int(math.Round(float64(height) * HEIGHT_RATIO)),
		}
	}
	borders := NewBorderLayer(s, fc.Features, mapContainer)
	radarLayers, err := NewLastNLayers(s, mapContainer, 10, logger)
	if err != nil {
		logger.Fatal(err)
	}
	// radar := NewRadarLayer(s, mapContainer, time.Now(), logger)

	var boundWidth, boundHeight int
	if mapContainer == nil {
		boundWidth, boundHeight = width*2, height*4
	} else {
		boundWidth, boundHeight = mapContainer.Width*2, mapContainer.Height*4
	}
	zoom := 5000
	bound := FindBound(center, boundWidth, boundHeight, zoom)

	radarLayers[0].Render(bound, mapContainer)
	s.Show()
	borders.Render(bound, mapContainer)
	s.Show()

	for i := 0; i < (len(radarLayers)-1)*3; i++ {
		s.SetContent(8+i, height-8, '-', nil, tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(tcell.ColorReset))
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	tickerDone := make(chan bool)
	mainDone := make(chan bool)

	go func() {
		for {
			select {
			case <-tickerDone:
				return
			case <-ticker.C:
				s.PostEvent(&IndexRadarLayerEvent{Time: time.Now()})
			}
		}
	}()

	layerIndex := 0
	go func(mainDone chan bool) {
		for {
			// Poll event
			ev := s.PollEvent()

			// Process event
			switch ev := ev.(type) {
			case *tcell.EventResize:
				s.Sync()
			case *tcell.EventKey:
				if ev.Key() == tcell.KeyEscape || ev.Key() == tcell.KeyCtrlC {
					// quit
					return
				} else if ev.Rune() == 'c' || ev.Rune() == 'C' {
					// clear
					s.Clear()
				} else if ev.Rune() == 'd' || ev.Rune() == 'D' {
					// zoom in
					zoom -= 1000
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'u' || ev.Rune() == 'U' {
					// zoom out
					zoom += 1000
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'l' || ev.Rune() == 'L' {
					// right
					center = orb.Point{center[0] + 100000, center[1]}
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'h' || ev.Rune() == 'H' {
					// left
					center = orb.Point{center[0] - 100000, center[1]}
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'j' || ev.Rune() == 'J' {
					// down
					center = orb.Point{center[0], center[1] - 100000}
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'k' || ev.Rune() == 'K' {
					// up
					center = orb.Point{center[0], center[1] + 100000}
					bound := FindBound(center, boundWidth, boundHeight, zoom)
					stack(s, bound, mapContainer, borders, radarLayers[layerIndex], debounced)
				} else if ev.Rune() == 'q' || ev.Rune() == 'Q' {
					mainDone <- true
				}
			case *IndexRadarLayerEvent:
				layerIndex++
				if layerIndex == len(radarLayers) {
					layerIndex = 0
				}
				bound := FindBound(center, boundWidth, boundHeight, zoom)
				stack(s, bound, mapContainer, borders, radarLayers[layerIndex], nil)
				for i := range radarLayers {
					if i != layerIndex {
						s.SetContent(8+(i*3), height-8, 0x2022, nil, tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(tcell.ColorReset))
					} else {
						s.SetContent(8+(i*3), height-8, '|', nil, tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(tcell.ColorReset))
					}
				}
			}
		}
	}(mainDone)

	// TODO: handle signals correctly
	<-mainDone
	tickerDone <- true
	ticker.Stop()
}

func stack(s tcell.Screen, bound orb.Bound, container *Container, border, radar Layer, debounced func(f func())) {
	// TODO: s.Clear is clearing the whole screen, should write an implementation to only clear the map container
	// to prevent clearing other parts of the UI
	border.Clear()
	radar.Clear()
	// ticker.Stop()
	f := func() {
		// ticker.Reset(50 * time.Millisecond)
		border.Clear()
		radar.Render(bound, container)
		border.Render(bound, container)
		// tickerDone <- true
		s.Show()
	}
	if debounced != nil {
		debounced(f)
	} else {
		f()
	}
	border.Render(bound, container)
	s.Show()
}

func getThrobberChar(position, index int) rune {
	runeIndex := 5 - int(math.Abs(float64(position)-float64(index)))
	// runeIndex := ((position - index) + 8) % 8
	if runeIndex <= 0 {
		return 0x2581
	}
	return rune(0x2581 + runeIndex - 1)
}
