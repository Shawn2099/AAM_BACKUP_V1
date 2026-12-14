//go:build sim && !windows

package main

import "errors"

var errWindows = errors.New("this command needs Windows")

func cmdRun([]string) error      { return errWindows }
func cmdCleanup([]string) error  { return errWindows }
func cmdDiskload([]string) error { return errWindows }
func cmdNaswarm([]string) error  { return errWindows }
func cmdOversee([]string) error  { return errWindows }
func cmdEvidence([]string) error { return errWindows }
