package orchestrator

import (
	"maps"
	"slices"
	"sync"
)

// DefaultExtractor is the memory.extractor value that takes the first registered extractor by name.
const DefaultExtractor = "default"

var (
	extractorsMu sync.RWMutex
	extractors   = make(map[string]Extractor)
)

// RegisterExtractor makes extractor available under name to the orchestrator
// built from config. A later registration under the same name replaces the
// earlier one.
func RegisterExtractor(name string, extractor Extractor) {
	extractorsMu.Lock()
	defer extractorsMu.Unlock()
	extractors[name] = extractor
}

func lookupExtractor(name string) Extractor {
	extractorsMu.RLock()
	defer extractorsMu.RUnlock()
	if extractor, registered := extractors[name]; registered || name != DefaultExtractor {
		return extractor
	}
	if names := slices.Sorted(maps.Keys(extractors)); len(names) > 0 {
		return extractors[names[0]]
	}
	return nil
}
