package report

import "io"

const (
	baselineInput InputID = 0
	partialInput  InputID = 1
)

type stitchPlan struct {
	header   Header
	baseline remap
	partial  remap
}

func planStitch(baseline, partial Header, replaced func(Subject) bool) (stitchPlan, error) {
	if field, left, right, differs := firstDifference(baseline, partial); differs {
		return stitchPlan{}, &HeaderMismatch{Field: field, First: baselineInput, Second: partialInput, Left: left, Right: right}
	}
	old, rerun := baseline.Tests.subjects, partial.Tests.subjects
	names := make([]Subject, 0, len(old)+len(rerun))
	kept := make(remap, 0, len(old))
	renamed := make(remap, 0, len(rerun))
	for len(old) > 0 || len(rerun) > 0 {
		order := 0
		switch {
		case len(rerun) == 0:
			order = -1
		case len(old) == 0:
			order = 1
		default:
			order = CompareSubjects(old[0], rerun[0])
		}
		if order <= 0 {
			name := old[0]
			old = old[1:]
			if order == 0 || replaced(name) {
				kept = append(kept, mappedIndex{})
			} else {
				index, err := nextIndex(len(names))
				if err != nil {
					return stitchPlan{}, err
				}
				kept = append(kept, mappedIndex{index: index, kept: true})
				names = append(names, name)
			}
		}
		if order >= 0 {
			index, err := nextIndex(len(names))
			if err != nil {
				return stitchPlan{}, err
			}
			renamed = append(renamed, mappedIndex{index: index, kept: true})
			names = append(names, rerun[0])
			rerun = rerun[1:]
		}
	}
	return stitchPlan{
		header:   Header{Generator: baseline.Generator, Settings: baseline.Settings, Paths: baseline.Paths, Tests: TestTable{subjects: names}},
		baseline: kept,
		partial:  renamed,
	}, nil
}

type stitchInput struct {
	file    FileCoverage
	present bool
}

func stitchUnchanged(path SourcePath, old, rerun stitchInput) (stitchInput, error) {
	if !old.present {
		return rerun, nil
	}
	if !rerun.present {
		return old, nil
	}
	union, conflict := unionFiles(old.file, rerun.file)
	if conflict != nil {
		return stitchInput{}, conflict.conflict(path, baselineInput, partialInput)
	}
	return stitchInput{file: union, present: true}, nil
}

func stitchChanged(tests TestTable, path SourcePath, old, rerun stitchInput) (stitchInput, error) {
	if old.present {
		for hits := range old.file.HitSets() {
			if len(hits.indexes) == 0 {
				continue
			}
			subject, _ := tests.Subject(hits.indexes[0])
			return stitchInput{}, &StaleEntry{Path: path, Test: subject.String()}
		}
	}
	return rerun, nil
}

func StitchStreams(baseline, partial io.Reader, replaced func(Subject) bool, changed func(SourcePath) bool, out io.Writer) error {
	old, err := OpenReport(baseline)
	if err != nil {
		return &InputReadError{Input: baselineInput, Err: err}
	}
	rerun, err := OpenReport(partial)
	if err != nil {
		return &InputReadError{Input: partialInput, Err: err}
	}
	plan, err := planStitch(old.header, rerun.header, replaced)
	if err != nil {
		return err
	}
	writer, err := BeginReport(out, plan.header)
	if err != nil {
		return &WriteError{Err: err}
	}
	if err := stitchReaders(old, rerun, plan, changed, writer); err != nil {
		return err
	}
	if err := writer.Finish(); err != nil {
		return &WriteError{Err: err}
	}
	return nil
}

func stitchReaders(baseline, partial *ReportReader, plan stitchPlan, changed func(SourcePath) bool, writer *ReportWriter) error {
	prefetch := newPrefetcher()
	defer prefetch.stop()
	old, err := prefetch.start(baselineInput, baseline, plan.header.Paths, plan.baseline)
	if err != nil {
		return err
	}
	rerun, err := prefetch.start(partialInput, partial, plan.header.Paths, plan.partial)
	if err != nil {
		return err
	}
	sources := []*streamSource{old, rerun}
	for {
		path, found := minimumHead(sources)
		if !found {
			return nil
		}
		var before, after stitchInput
		if before.file, before.present, err = old.takeAt(path); err != nil {
			return err
		}
		if after.file, after.present, err = rerun.takeAt(path); err != nil {
			return err
		}
		var stitched stitchInput
		if changed(path) {
			stitched, err = stitchChanged(plan.header.Tests, path, before, after)
		} else {
			stitched, err = stitchUnchanged(path, before, after)
		}
		if err != nil {
			return err
		}
		if !stitched.present {
			continue
		}
		if err := writer.Entry(path, stitched.file); err != nil {
			return &WriteError{Err: err}
		}
	}
}
