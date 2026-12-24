// Copyright 2026 Ilean Monterrubio Jr
// SPDX-License-Identifier: Apache-2.0

package installer

func findItem(items []InstallItem, name string) *InstallItem {
	for _, item := range items {
		if item.Name == name {
			return &item
		}
	}
	return nil
}
