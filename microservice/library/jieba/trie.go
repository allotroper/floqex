package jieba

import "strings"

type TrieNode struct {
	children map[rune]*TrieNode
	end      bool
	length   int
}

func (t *TrieNode) insert(word string) {
	node := t
	for _, ch := range word {
		if node.children == nil {
			node.children = make(map[rune]*TrieNode)
		}
		if _, ok := node.children[ch]; !ok {
			node.children[ch] = &TrieNode{}
		}
		node = node.children[ch]
	}
	node.end = true
	node.length = len([]rune(word))
}

func buildTrie(forbidden []string) *TrieNode {
	root := &TrieNode{}
	for _, word := range forbidden {
		root.insert(word)
	}
	return root
}

func filterRemoves(input string, removes []string) string {
	root := buildTrie(removes)
	runes := []rune(input)
	mask := make([]bool, len(runes))

	for i := 0; i < len(runes); i++ {
		node := root
		j := i
		for j < len(runes) && node != nil {
			node = node.children[runes[j]]
			if node != nil && node.end {
				for k := i; k < i+node.length && k < len(runes); k++ {
					mask[k] = true
				}
				break
			}
			j++
		}
	}

	var builder strings.Builder
	for i, r := range runes {
		if !mask[i] {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}
