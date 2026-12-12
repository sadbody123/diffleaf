package dataset

import (
	"errors"
	"sort"
)

func Compare(before, after Snapshot) (Diff, error) {
	if before.Dataset != after.Dataset {
		return Diff{}, errors.New("cannot compare different datasets")
	}
	d := Diff{Version: Version, Dataset: after.Dataset, BeforeHash: before.DataHash, AfterHash: after.DataHash, BeforeTime: before.CapturedAt, AfterTime: after.CapturedAt, BeforeSources: before.Sources, AfterSources: after.Sources, RulesChanged: before.RulesHash != after.RulesHash, ParserChanged: before.Parser != after.Parser, Changes: []Change{}, Reasons: []string{}}
	oldSources := map[string]string{}
	newSources := map[string]string{}
	for _, s := range before.Sources {
		oldSources[s.ID] = s.SHA256
	}
	for _, s := range after.Sources {
		newSources[s.ID] = s.SHA256
	}
	d.SourceChanged = valueHash(oldSources) != valueHash(newSources)
	if !before.Quality.Valid || !before.Quality.Complete || !after.Quality.Valid || !after.Quality.Complete {
		d.Blocked = true
		d.Reasons = append(d.Reasons, "Invalid/incomplete capture: no data update or deletion is proposed.")
		d.Reasons = append(d.Reasons, after.Quality.Errors...)
		return d, nil
	}
	if d.RulesChanged || d.ParserChanged {
		d.Blocked = true
		d.Reasons = append(d.Reasons, "Extraction rules or parser changed: review and establish a new baseline explicitly; these are not source-only changes.")
	}
	left, right := map[string]Record{}, map[string]Record{}
	for _, r := range before.Records {
		left[r.SourceID+"\x00"+r.Key] = r
	}
	for _, r := range after.Records {
		right[r.SourceID+"\x00"+r.Key] = r
	}
	ids := map[string]bool{}
	for id := range left {
		ids[id] = true
	}
	for id := range right {
		ids[id] = true
	}
	for _, id := range sortedKeys(ids) {
		a, aOK := left[id]
		b, bOK := right[id]
		change := Change{Kind: "changed", SourceID: b.SourceID, Key: b.Key, Fields: []FieldChange{}}
		if !aOK {
			change.Kind = "added"
		}
		if !bOK {
			change.Kind, change.SourceID, change.Key = "removal_proposed", a.SourceID, a.Key
		}
		fields := map[string]bool{}
		for f := range a.Values {
			fields[f] = true
		}
		for f := range b.Values {
			fields[f] = true
		}
		for _, f := range sortedKeys(fields) {
			av, ap := a.Values[f]
			bv, bp := b.Values[f]
			if ap == bp && valueHash(av) == valueHash(bv) {
				continue
			}
			fc := FieldChange{Field: f, Before: av, After: bv, BeforePresent: ap, AfterPresent: bp}
			if loc, ok := a.Evidence[f]; ok {
				fc.BeforeEvidence = &loc
			}
			if loc, ok := b.Evidence[f]; ok {
				fc.AfterEvidence = &loc
			}
			change.Fields = append(change.Fields, fc)
		}
		if len(change.Fields) > 0 || !aOK || !bOK {
			d.Changes = append(d.Changes, change)
		}
	}
	sort.Slice(d.Changes, func(i, j int) bool {
		return d.Changes[i].SourceID+"\x00"+d.Changes[i].Key < d.Changes[j].SourceID+"\x00"+d.Changes[j].Key
	})
	return d, nil
}
