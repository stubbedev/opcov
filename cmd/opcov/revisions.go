package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/failure"
	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/scripts"
)

const (
	gitProgram       = "git"
	gitDirectory     = "-C"
	gitHead          = "HEAD"
	gitAdded         = "A"
	gitMissing       = "missing"
	gitCommitSuffix  = "^{commit}"
	gitObjectFormat  = "%s:./%s\n"
	workingTree      = "the working tree"
	revisionsSource  = "the diff from %s to %s"
	errGitRun        = "cannot run git %s: %v"
	errGitFailed     = "git %s failed: %s"
	errNoCommit      = "%s names no commit: %v"
	errCatFileRun    = "cannot run git cat-file: %v"
	errCatFileRead   = "cannot read git cat-file: %v"
	errCatFileWrite  = "cannot write to git cat-file: %v"
	errCatFileStatus = "git cat-file failed: %v"
	errGitNoFile     = "git has no %s at %s: %s"
)

var (
	gitSettings = []string{"-c", "core.quotePath=false", "-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false"}
	inputPaths  = []string{"--", "*" + scripts.Extension, index.RootManifest}
)

type revisions struct {
	source     string
	diff       []byte
	head       map[string]index.Overlaid
	baseCommit string
	headCommit string
}

func git(root string, arguments ...string) ([]byte, *failure.Failure) {
	command := exec.Command(gitProgram, append(append([]string{gitDirectory, root}, gitSettings...), arguments...)...) //nolint:gosec
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	shown := strings.Join(arguments, " ")
	if _, exited := errors.AsType[*exec.ExitError](err); exited {
		return nil, failure.NewFailed(fmt.Sprintf(errGitFailed, shown, strings.TrimSpace(stderr.String())))
	}
	if err != nil {
		return nil, failure.NewFailed(fmt.Sprintf(errGitRun, shown, err))
	}
	return output, nil
}

func gitCommit(root, revision string) (string, *failure.Failure) {
	output, failed := git(root, "rev-parse", "--verify", "--quiet", revision+gitCommitSuffix)
	if failed != nil {
		return "", failure.NewFailed(fmt.Sprintf(errNoCommit, revision, failed))
	}
	return strings.TrimSpace(string(output)), nil
}

func nulFields(output []byte) []string {
	var fields []string
	for field := range bytes.SplitSeq(output, []byte{0}) {
		if len(field) > 0 {
			fields = append(fields, string(field))
		}
	}
	return fields
}

func gitContents(root, revision string, wanted []string) ([][]byte, *failure.Failure) {
	command := exec.Command(gitProgram, gitDirectory, root, "cat-file", "--batch") //nolint:gosec
	var requests strings.Builder
	for _, path := range wanted {
		fmt.Fprintf(&requests, gitObjectFormat, revision, path)
	}
	command.Stdin = strings.NewReader(requests.String())
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, failure.NewFailed(fmt.Sprintf(errCatFileRun, err))
	}
	if err := command.Start(); err != nil {
		return nil, failure.NewFailed(fmt.Sprintf(errCatFileRun, err))
	}
	found, failed := readObjects(bufio.NewReader(stdout), revision, wanted)
	if failed != nil {
		if waited := command.Wait(); waited != nil {
			return nil, failure.NewFailed(errors.Join(failed, waited).Error())
		}
		return nil, failed
	}
	if err := command.Wait(); err != nil {
		return nil, failure.NewFailed(fmt.Sprintf(errCatFileStatus, err))
	}
	return found, nil
}

func readObjects(reader *bufio.Reader, revision string, wanted []string) ([][]byte, *failure.Failure) {
	found := make([][]byte, 0, len(wanted))
	for _, path := range wanted {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, failure.NewFailed(fmt.Sprintf(errCatFileRead, err))
		}
		header = strings.TrimRight(header, "\n")
		size, err := strconv.Atoi(header[strings.LastIndexByte(header, ' ')+1:])
		if err != nil || strings.HasSuffix(header, gitMissing) {
			return nil, failure.NewFailed(fmt.Sprintf(errGitNoFile, path, revision, header))
		}
		content := make([]byte, size+1)
		if _, err := io.ReadFull(reader, content); err != nil {
			return nil, failure.NewFailed(fmt.Sprintf(errCatFileRead, err))
		}
		found = append(found, content[:size])
	}
	return found, nil
}

func headOverlay(root, head string) (map[string]index.Overlaid, *failure.Failure) {
	differing, failed := git(root, append([]string{"diff", "--name-status", "--no-renames", "--relative", "-z", head}, inputPaths...)...)
	if failed != nil {
		return nil, failed
	}
	fields := nulFields(differing)
	overlay := map[string]index.Overlaid{}
	var fromHead []string
	for i := 0; i+1 < len(fields); i += 2 {
		status, path := fields[i], fields[i+1]
		if status == gitAdded {
			overlay[path] = index.Absent()
			continue
		}
		fromHead = append(fromHead, path)
	}
	untracked, failed := git(root, append([]string{"ls-files", "--others", "--exclude-standard", "-z"}, inputPaths...)...)
	if failed != nil {
		return nil, failed
	}
	for _, path := range nulFields(untracked) {
		overlay[path] = index.Absent()
	}
	contents, failed := gitContents(root, head, fromHead)
	if failed != nil {
		return nil, failed
	}
	for i, path := range fromHead {
		overlay[path] = index.Contents(contents[i])
	}
	return overlay, nil
}

func readRevisions(root, base string, head *string) (revisions, *failure.Failure) {
	var headCommit string
	if head != nil {
		commit, failed := gitCommit(root, *head)
		if failed != nil {
			return revisions{}, failed
		}
		headCommit = commit
	}
	tip := headCommit
	if head == nil {
		commit, failed := gitCommit(root, gitHead)
		if failed != nil {
			return revisions{}, failed
		}
		tip = commit
	}
	baseCommit, failed := gitCommit(root, base)
	if failed != nil {
		return revisions{}, failed
	}
	merged, failed := git(root, "merge-base", baseCommit, tip)
	if failed != nil {
		return revisions{}, failed
	}
	mergeBase := strings.TrimSpace(string(merged))
	arguments := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--relative", "--src-prefix=a/", "--dst-prefix=b/", mergeBase}
	shownHead := workingTree
	overlay := map[string]index.Overlaid{}
	if head != nil {
		arguments = append(arguments, headCommit)
		shownHead = *head
		overlay, failed = headOverlay(root, headCommit)
		if failed != nil {
			return revisions{}, failed
		}
	}
	diff, failed := git(root, arguments...)
	if failed != nil {
		return revisions{}, failed
	}
	return revisions{source: fmt.Sprintf(revisionsSource, base, shownHead), diff: diff, head: overlay, baseCommit: mergeBase, headCommit: tip}, nil
}
