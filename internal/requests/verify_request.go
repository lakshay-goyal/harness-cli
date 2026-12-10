package requests

import "harness_cli/internal/apperrors/sharederrors"

// MaxVerifySamples is the largest --k (matches S40 MaxEvalSamples).
const MaxVerifySamples = 20

// Limits and layer names of `forge verify`.
const (
	maxVerifyNodeIDLength = 64
	verifyLayerL1         = "L1"
	verifyLayerL4         = "L4"
)

// verifyLayerNames are the layers --layer accepts, in ladder order.
var verifyLayerNames = []string{"L0", "L1", "L2", "L3", "L4"}

// VerifyRequest is the input of forge verify and of VerifyService.
type VerifyRequest struct {
	TopLayer      string   // --layer: "L0".."L4"; blank = L4 (L1 when NodeID is set)
	NodeID        string   // --node: verify one node (layers L0 and L1 only)
	K             int      // --k: samples per llm eval case; 0 = the node's verify.k or S40's default
	Full          bool     // --full: never take the fast path
	ScopedNodeIDs []string // set by S63 from the S52 re-verify plan; nil = not scoped
}

// Validate checks the shape of the request (R01, R02).
func (request VerifyRequest) Validate() error {
	if err := request.validateLayerAndNodeNames(); err != nil {
		return err
	}
	if err := request.validateNodeCombinations(); err != nil {
		return err
	}
	return request.validateSamplesAndScope()
}

// validateLayerAndNodeNames checks the shape of --layer and --node.
func (request VerifyRequest) validateLayerAndNodeNames() error {
	if request.TopLayer != "" && !isVerifyLayerName(request.TopLayer) {
		return sharederrors.NewErrInvalidInput("layer", "must be one of L0, L1, L2, L3, L4")
	}
	if request.NodeID != "" && !isNodeIdentifier(request.NodeID) {
		return sharederrors.NewErrInvalidInput("node", "must be a node id like draft_post")
	}
	return nil
}

// validateNodeCombinations checks that --node is not mixed with a layer above L1 or with a scoped re-verify.
func (request VerifyRequest) validateNodeCombinations() error {
	if request.NodeID != "" && request.TopLayer != "" && request.TopLayer != verifyLayerL1 {
		return sharederrors.NewErrInvalidInput("node", "--node runs layers L0 and L1 only")
	}
	if request.NodeID != "" && len(request.ScopedNodeIDs) > 0 {
		return sharederrors.NewErrInvalidInput("node", "cannot be combined with a scoped re-verify")
	}
	return nil
}

// validateSamplesAndScope checks --k and the scoped node ids.
func (request VerifyRequest) validateSamplesAndScope() error {
	if request.K < 0 || request.K > MaxVerifySamples {
		return sharederrors.NewErrInvalidInput("k", "must be between 0 and 20")
	}
	for _, scopedNodeID := range request.ScopedNodeIDs {
		if !isNodeIdentifier(scopedNodeID) {
			return sharederrors.NewErrInvalidInput("scoped_node_ids", "must be node ids like draft_post")
		}
	}
	return nil
}

// EffectiveTopLayer returns the top layer to run: TopLayer, else L1 with a NodeID, else L4.
func (request VerifyRequest) EffectiveTopLayer() string {
	if request.TopLayer != "" {
		return request.TopLayer
	}
	if request.NodeID != "" {
		return verifyLayerL1
	}
	return verifyLayerL4
}

// IsFullRun reports whether the run covers L0 to L4 for every node (scoped runs count as full).
func (request VerifyRequest) IsFullRun() bool {
	return request.NodeID == "" && request.EffectiveTopLayer() == verifyLayerL4
}

// isVerifyLayerName reports whether the text is exactly one of L0 … L4.
func isVerifyLayerName(text string) bool {
	for _, layerName := range verifyLayerNames {
		if text == layerName {
			return true
		}
	}
	return false
}

// isNodeIdentifier reports whether the text matches ^[a-z][a-z0-9_]{0,63}$, checked byte by byte.
func isNodeIdentifier(text string) bool {
	if text == "" || len(text) > maxVerifyNodeIDLength {
		return false
	}
	if text[0] < 'a' || text[0] > 'z' {
		return false
	}
	for index := 1; index < len(text); index++ {
		if !isNodeIdentifierCharacter(text[index]) {
			return false
		}
	}
	return true
}

// isNodeIdentifierCharacter reports whether a byte is a lower-case letter, a digit or an underscore.
func isNodeIdentifierCharacter(character byte) bool {
	isLowerLetter := character >= 'a' && character <= 'z'
	isDigit := character >= '0' && character <= '9'
	return isLowerLetter || isDigit || character == '_'
}
