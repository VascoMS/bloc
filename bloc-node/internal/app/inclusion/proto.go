package inclusion

import (
	"io"

	"bloc-node/internal/pb/blocv1"
	"google.golang.org/protobuf/proto"
)

// EncodeList serializes an inclusion list with the generated BLOC protobuf
// schema used as the ACS proposal payload.
func EncodeList(list InclusionList) ([]byte, error) {
	return proto.Marshal(&blocv1.InclusionList{
		Slot:               list.Slot,
		OperatorId:         list.OperatorID,
		SignedPlaceholders: list.Items,
	})
}

// DecodeList parses an ACS proposal payload. NewAgreedSet assigns canonical
// list hashes once all accepted proposals have been decoded, and Merge checks
// the entries.
func DecodeList(data []byte) (InclusionList, error) {
	var msg blocv1.InclusionList
	if err := proto.Unmarshal(data, &msg); err != nil {
		return InclusionList{}, err
	}
	if msg.GetSlot() == 0 {
		return InclusionList{}, io.ErrUnexpectedEOF
	}
	return InclusionList{Slot: msg.GetSlot(), OperatorID: msg.GetOperatorId(), Items: msg.GetSignedPlaceholders()}, nil
}
