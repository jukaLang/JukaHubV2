package main

// ytjson.go — finding a few things in a large JSON answer without decoding
// all of it.
//
// The site's page answers (the watch page's "next", a channel's "browse") are
// several hundred kilobytes of nested renderers, and the handful of objects the
// app wants — a video card, a chapter list, the channel's name — sit at depths
// and under parents that change every few months. Decoding the whole tree into
// maps costs megabytes of garbage on a 1 GB handheld, and a struct that spells
// out today's path to each object reads nothing the day the path moves.
//
// jsonEachKey walks the bytes once and hands over the raw value of every
// member with a wanted name, wherever it sits; the caller decodes just that
// value into a small struct. A renderer that moves to another parent is still
// found, and nothing else is ever built in memory.

// jsonEachKey walks data and calls visit with the raw value of every object
// member whose name is in want, in document order. A value handed to visit is
// not walked into: a wanted name inside it is the visitor's to look for, with
// another call on that value. Input that stops being JSON ends the walk there;
// what was found before it stays found.
func jsonEachKey(data []byte, want map[string]bool, visit func(key string, value []byte)) {
	// object says, for each level of nesting, whether it is an object (true)
	// or an array.
	var object []bool
	// name is true where the next string is a member's name: after an
	// object's brace, and after each comma inside one.
	name := false
	n := len(data)
	for i := 0; i < n; {
		switch data[i] {
		case '{':
			object = append(object, true)
			name = true
			i++
		case '[':
			object = append(object, false)
			name = false
			i++
		case '}', ']':
			if len(object) == 0 {
				return
			}
			object = object[:len(object)-1]
			name = false
			i++
		case ',':
			name = len(object) > 0 && object[len(object)-1]
			i++
		case '"':
			end := jsonStringEnd(data, i)
			if end < 0 {
				return
			}
			if !name {
				i = end
				continue
			}
			name = false
			key := data[i+1 : end-1]
			i = jsonSkipSpace(data, end)
			if i >= n || data[i] != ':' {
				return
			}
			i = jsonSkipSpace(data, i+1)
			if !want[string(key)] {
				// The value is walked by the loop like any other.
				continue
			}
			stop := jsonValueEnd(data, i)
			if stop < 0 {
				return
			}
			visit(string(key), data[i:stop])
			i = stop
		default:
			i++
		}
	}
}

// jsonFirst is the first value in data under name, or nil when there is none.
func jsonFirst(data []byte, name string) []byte {
	var found []byte
	jsonEachKey(data, map[string]bool{name: true}, func(_ string, value []byte) {
		if found == nil {
			found = value
		}
	})
	return found
}

// jsonStringEnd returns the index just past the string that opens at data[i],
// or -1 when it never closes.
func jsonStringEnd(data []byte, i int) int {
	for j := i + 1; j < len(data); j++ {
		switch data[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return -1
}

// jsonSkipSpace returns the first index at or after i that is not white space.
func jsonSkipSpace(data []byte, i int) int {
	for i < len(data) && (data[i] == ' ' || data[i] == '\n' || data[i] == '\t' || data[i] == '\r') {
		i++
	}
	return i
}

// jsonValueEnd returns the index just past the value that starts at data[i]:
// a string, an object or an array with everything inside it, or a bare number
// or word. -1 when the value is cut short.
func jsonValueEnd(data []byte, i int) int {
	if i >= len(data) {
		return -1
	}
	switch data[i] {
	case '"':
		return jsonStringEnd(data, i)
	case '{', '[':
		depth := 0
		for j := i; j < len(data); j++ {
			switch data[j] {
			case '"':
				end := jsonStringEnd(data, j)
				if end < 0 {
					return -1
				}
				j = end - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return -1
	}
	j := i
	for j < len(data) {
		switch data[j] {
		case ',', '}', ']', ' ', '\n', '\t', '\r':
			return j
		}
		j++
	}
	return j
}
