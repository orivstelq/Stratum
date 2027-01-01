//go:build darwin

package main

import "errors"

func watchOpens(root, ready string) error { return errors.New("kernel open observer requires Linux") }
