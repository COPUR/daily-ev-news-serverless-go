package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// ContentPolicyPath is where the definition of acceptable committed content
// lives, relative to the repository root.
const ContentPolicyPath = "tools/config/committed-content.json"

// contentPolicy is what this tool will accept as committed content.
//
// It is loaded from tools/config/committed-content.json rather than written
// here, because scripts/verify_artifacts.py applies the same byte test and the
// two cannot call each other: the artifact-integrity workflow installs no Go
// toolchain, so the Python gate cannot shell out to this one, and this one must
// run with no Python assumption. N-47 named the two ways out of that — one
// calls the other, or a third artefact both read — and the third artefact is
// what this reads. Neither tool keeps a private copy of these bytes, so the two
// cannot disagree about what a compiled executable is.
type contentPolicy struct {
	// Magic is the leading bytes of the formats a Go toolchain can emit.
	Magic [][]byte
	// DOSSignature, LfanewOffset, LfanewLength and PESignature describe how a
	// Windows PE is confirmed: read e_lfanew from the DOS header and follow it
	// to the signature it names. See the rationale in the JSON.
	DOSSignature []byte
	LfanewOffset int
	LfanewLength int
	PESignature  []byte
	// Exceptions names the paths allowed to hold something other than text.
	// A compiled executable is never exempt; the binary rule answers first.
	Exceptions map[string]bool
}

// headerLength is how many bytes of each file the rules read. It is derived
// from the policy rather than fixed, so widening the DOS header in one place
// widens what both gates read.
//
// It is not where a PE signature has to live: that offset is followed from the
// file, so this bounds what is read for every file in the tree rather than what
// a PE is allowed to be (N-48).
func (p contentPolicy) headerLength() int {
	length := p.LfanewOffset + p.LfanewLength + len(p.PESignature)
	for _, magic := range p.Magic {
		if len(magic) > length {
			length = len(magic)
		}
	}
	return length
}

// policyFile is the on-disk shape. Only the fields the rules use are read; the
// rationale strings beside them are for the reviewer, not for this.
type policyFile struct {
	SchemaVersion   int `json:"schemaVersion"`
	ExecutableMagic []struct {
		Hex    string `json:"hex"`
		Format string `json:"format"`
	} `json:"executableMagic"`
	PortableExecutable struct {
		DOSSignatureHex string `json:"dosSignatureHex"`
		LfanewOffset    int    `json:"lfanewOffset"`
		LfanewLength    int    `json:"lfanewLength"`
		SignatureHex    string `json:"signatureHex"`
	} `json:"portableExecutable"`
	Exceptions []struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
	} `json:"exceptions"`
}

// loadContentPolicy reads the shared definition from a repository root.
//
// Every failure is an error rather than a fallback. A gate that quietly
// narrows itself when its rules go missing is worse than one that stops: the
// built-in copy it would fall back to is exactly the private second definition
// this file exists to remove.
func loadContentPolicy(root string) (contentPolicy, error) {
	path := filepath.Join(root, filepath.FromSlash(ContentPolicyPath))
	raw, err := os.ReadFile(path)
	if err != nil {
		return contentPolicy{}, fmt.Errorf("reading %s: %w", ContentPolicyPath, err)
	}
	var file policyFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return contentPolicy{}, fmt.Errorf("parsing %s: %w", ContentPolicyPath, err)
	}
	if file.SchemaVersion != 1 {
		return contentPolicy{}, fmt.Errorf("%s: schemaVersion %d is not one this tool reads", ContentPolicyPath, file.SchemaVersion)
	}
	if len(file.ExecutableMagic) == 0 {
		return contentPolicy{}, fmt.Errorf("%s: executableMagic is empty, which would refuse nothing", ContentPolicyPath)
	}

	policy := contentPolicy{Exceptions: map[string]bool{}}
	for _, entry := range file.ExecutableMagic {
		magic, err := decodeHex(entry.Hex)
		if err != nil {
			return contentPolicy{}, fmt.Errorf("%s: executableMagic %q: %w", ContentPolicyPath, entry.Hex, err)
		}
		// Shorter than four bytes and it starts matching prose, which is how a
		// rule becomes one reviewers learn to skip.
		if len(magic) < 4 {
			return contentPolicy{}, fmt.Errorf("%s: executableMagic %q is shorter than four bytes", ContentPolicyPath, entry.Hex)
		}
		policy.Magic = append(policy.Magic, magic)
	}

	pe := file.PortableExecutable
	if policy.DOSSignature, err = decodeHex(pe.DOSSignatureHex); err != nil {
		return contentPolicy{}, fmt.Errorf("%s: portableExecutable.dosSignatureHex: %w", ContentPolicyPath, err)
	}
	if policy.PESignature, err = decodeHex(pe.SignatureHex); err != nil {
		return contentPolicy{}, fmt.Errorf("%s: portableExecutable.signatureHex: %w", ContentPolicyPath, err)
	}
	policy.LfanewOffset, policy.LfanewLength = pe.LfanewOffset, pe.LfanewLength
	if len(policy.DOSSignature) == 0 || len(policy.PESignature) == 0 {
		return contentPolicy{}, fmt.Errorf("%s: the PE signatures must not be empty", ContentPolicyPath)
	}
	// Four bytes is what a little-endian uint32 e_lfanew occupies, and reading
	// any other width would mean a different field.
	if policy.LfanewOffset < len(policy.DOSSignature) || policy.LfanewLength != 4 {
		return contentPolicy{}, fmt.Errorf("%s: portableExecutable offset %d/length %d cannot describe e_lfanew", ContentPolicyPath, policy.LfanewOffset, policy.LfanewLength)
	}

	for _, entry := range file.Exceptions {
		// A path with no reason is an allowlist entry nobody has to justify,
		// which is the failure mode an allowlist has.
		if entry.Path == "" || entry.Reason == "" {
			return contentPolicy{}, fmt.Errorf("%s: every exception needs a path and a reason", ContentPolicyPath)
		}
		policy.Exceptions[entry.Path] = true
	}
	return policy, nil
}

func decodeHex(value string) ([]byte, error) {
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("not hex: %w", err)
	}
	return decoded, nil
}
