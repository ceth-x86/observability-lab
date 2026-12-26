package index

import (
	"slices"
	"sync"
)

// Label represents a key-value metric dimension.
type Label struct {
	Name  string
	Value string
}

// Labels is a slice of unique labels sorted by Name.
type Labels []Label

func (ls Labels) Len() int           { return len(ls) }
func (ls Labels) Less(i, j int) bool { return ls[i].Name < ls[j].Name }
func (ls Labels) Swap(i, j int)      { ls[i], ls[j] = ls[j], ls[i] }

// InvertedIndex stores postings lists mapping label names and values to SeriesIDs.
type InvertedIndex struct {
	mu          sync.RWMutex
	postings    map[string]map[string][]SeriesID
	seriesMap   map[SeriesID]Labels
	allPostings []SeriesID
}

// NewInvertedIndex initializes an empty InvertedIndex.
func NewInvertedIndex() *InvertedIndex {
	return &InvertedIndex{
		postings:  make(map[string]map[string][]SeriesID),
		seriesMap: make(map[SeriesID]Labels),
	}
}

// Add indexes a new SeriesID with the provided label set.
// It ensures that SeriesIDs inside posting lists maintain strict sorted order.
func (idx *InvertedIndex) Add(id SeriesID, ls Labels) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	// Store copy of labels sorted by name
	sortedLabels := append([]Label(nil), ls...)
	slices.SortFunc(sortedLabels, func(a, b Label) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		if a.Value < b.Value {
			return -1
		}
		if a.Value > b.Value {
			return 1
		}
		return 0
	})
	idx.seriesMap[id] = sortedLabels

	// Append to global postings if new
	if len(idx.allPostings) == 0 || idx.allPostings[len(idx.allPostings)-1] < id {
		idx.allPostings = append(idx.allPostings, id)
	} else {
		pos, found := slices.BinarySearch(idx.allPostings, id)
		if !found {
			idx.allPostings = slices.Insert(idx.allPostings, pos, id)
		}
	}

	// Index each label
	for _, l := range sortedLabels {
		valMap, ok := idx.postings[l.Name]
		if !ok {
			valMap = make(map[string][]SeriesID)
			idx.postings[l.Name] = valMap
		}

		pList := valMap[l.Value]
		if len(pList) == 0 || pList[len(pList)-1] < id {
			valMap[l.Value] = append(pList, id)
		} else {
			pos, found := slices.BinarySearch(pList, id)
			if !found {
				valMap[l.Value] = slices.Insert(pList, pos, id)
			}
		}
	}
}

// Postings returns an iterator over all SeriesIDs associated with a specific label name and value.
func (idx *InvertedIndex) Postings(name, value string) Postings {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	valMap, ok := idx.postings[name]
	if !ok {
		return Empty
	}
	pList, ok := valMap[value]
	if !ok || len(pList) == 0 {
		return Empty
	}
	return NewListPostings(pList)
}

// All returns an iterator over every registered SeriesID.
func (idx *InvertedIndex) All() Postings {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if len(idx.allPostings) == 0 {
		return Empty
	}
	return NewListPostings(idx.allPostings)
}

// PostingsCount returns the number of series associated with a label pair.
func (idx *InvertedIndex) PostingsCount(name, value string) int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	valMap, ok := idx.postings[name]
	if !ok {
		return 0
	}
	return len(valMap[value])
}

// LabelValues returns all unique values registered for a label name.
func (idx *InvertedIndex) LabelValues(name string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	valMap, ok := idx.postings[name]
	if !ok {
		return nil
	}
	values := make([]string, 0, len(valMap))
	for v := range valMap {
		values = append(values, v)
	}
	slices.Sort(values)
	return values
}

// LabelNames returns all registered label names in alphabetical order.
func (idx *InvertedIndex) LabelNames() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	names := make([]string, 0, len(idx.postings))
	for n := range idx.postings {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Series returns the label set for a given SeriesID.
func (idx *InvertedIndex) Series(id SeriesID) (Labels, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	ls, ok := idx.seriesMap[id]
	return ls, ok
}

// SeriesCount returns the total number of unique series in the index.
func (idx *InvertedIndex) SeriesCount() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	return len(idx.allPostings)
}
