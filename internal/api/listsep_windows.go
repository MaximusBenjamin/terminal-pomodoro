package api

import "golang.org/x/sys/windows/registry"

// listSeparator is what Excel on this computer expects between the values of a
// CSV file: the list separator in Windows' region settings.
func listSeparator() rune {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\International`, registry.QUERY_VALUE)
	if err != nil {
		return ','
	}
	defer key.Close()
	if sep, _, err := key.GetStringValue("sList"); err == nil && sep == ";" {
		return ';'
	}
	return ','
}
