package cfg

import (
	"slices"
	"strings"

	"github.com/stubbedev/opcov/internal/kind"
	"github.com/stubbedev/opcov/internal/strictjson"
)

const (
	fieldKey            = "key"
	fieldFile           = "file"
	fieldLineStart      = "line_start"
	fieldLineEnd        = "line_end"
	fieldFlags          = "flags"
	fieldBlocks         = "blocks"
	fieldHandlers       = "handlers"
	fieldOps            = "ops"
	fieldSuccessors     = "successors"
	fieldOpcode         = "opcode"
	fieldLine           = "line"
	fieldFirstProtected = "first_protected"
	fieldHandler        = "handler"
	fieldID             = "id"
	fieldOpStart        = "op_start"
	fieldOpEnd          = "op_end"
	fieldFrom           = "from"
	fieldTo             = "to"
	fieldKind           = "kind"
	fieldHeader         = "header"
	fieldBodyBlocks     = "body_blocks"
	fieldEdges          = "edges"
	fieldLoops          = "loops"
	fieldFunction       = "function"
	fieldDiagnostics    = "diagnostics"
	fieldBlock          = "block"
	fieldOp             = "op"
	fieldRaw            = "raw"
	fieldCount          = "count"
	structOp            = "Op"
	structBlockInput    = "BlockInput"
	structHandlerInput  = "HandlerInput"
	structFunctionInput = "FunctionInput"
	structBlock         = "BlockRepr"
	structEdge          = "Edge"
	structLoop          = "LoopRepr"
	structFunction      = "FunctionRepr"
	structAnalysis      = "Analysis"
	diagnosticEnum      = "Diagnostic"
	variantPrefix       = "variant Diagnostic::"
	diagnosticNameList  = "UnknownOpcode UnexpectedSuccessorCount UnstructuredLoop UnrecognizedArmChain"
)

var (
	opSpec            = strictjson.Struct{Name: structOp, Fields: strictjson.Fields(fieldOpcode, fieldLine)}
	blockInputSpec    = strictjson.Struct{Name: structBlockInput, Fields: strictjson.Fields(fieldFlags, fieldOps, fieldSuccessors)}
	handlerInputSpec  = strictjson.Struct{Name: structHandlerInput, Fields: strictjson.Fields(fieldFirstProtected, fieldHandler)}
	functionInputSpec = strictjson.Struct{Name: structFunctionInput, Fields: strictjson.Fields(fieldKey, fieldFile, fieldLineStart, fieldLineEnd, fieldFlags, fieldBlocks, fieldHandlers)}
	blockSpec         = strictjson.Struct{Name: structBlock, Fields: strictjson.Fields(fieldID, fieldOpStart, fieldOpEnd, fieldLineStart, fieldLineEnd, fieldFlags, fieldOps)}
	edgeSpec          = strictjson.Struct{Name: structEdge, Fields: strictjson.Fields(fieldFrom, fieldTo, fieldKind)}
	loopSpec          = strictjson.Struct{Name: structLoop, Fields: strictjson.Fields(fieldHeader, fieldBodyBlocks, fieldKind)}
	functionSpec      = strictjson.Struct{Name: structFunction, Fields: strictjson.Fields(fieldKey, fieldFile, fieldLineStart, fieldLineEnd, fieldFlags, fieldBlocks, fieldEdges, fieldLoops)}
	analysisSpec      = strictjson.Struct{Name: structAnalysis, Fields: strictjson.Fields(fieldFunction, fieldDiagnostics)}
	diagnosticNames   = strings.Fields(diagnosticNameList)
	diagnosticSpecs   = []strictjson.Struct{
		{Name: variantPrefix + diagnosticNames[0], Fields: strictjson.Fields(fieldBlock, fieldOp, fieldRaw)},
		{Name: variantPrefix + diagnosticNames[1], Fields: strictjson.Fields(fieldBlock, fieldOpcode, fieldCount)},
		{Name: variantPrefix + diagnosticNames[2], Fields: strictjson.Fields(fieldHeader)},
		{Name: variantPrefix + diagnosticNames[3], Fields: strictjson.Fields(fieldBlock)},
	}
)

func encodeBlockID(e *strictjson.Encoder, id BlockID) {
	e.Uint(uint64(id))
}

func decodeBlockID(d *strictjson.Decoder) (BlockID, error) {
	id, err := d.Uint32()
	return BlockID(id), err
}

func encodeOp(e *strictjson.Encoder, op Op) {
	e.BeginObject()
	e.Key(fieldOpcode)
	op.Opcode.EncodeJSON(e)
	e.Key(fieldLine)
	op.Line.EncodeJSON(e)
	e.EndObject()
}

func decodeOp(d *strictjson.Decoder) (Op, error) {
	var op Op
	err := d.Struct(opSpec, func(index int) (err error) {
		switch index {
		case 0:
			op.Opcode, err = DecodeOpcodeJSON(d)
		default:
			op.Line, err = DecodeLine(d)
		}
		return err
	})
	return op, err
}

func encodeOps(e *strictjson.Encoder, ops []Op) {
	strictjson.EncodeSlice(e, ops, encodeOp)
}

func encodeBlockIDs(e *strictjson.Encoder, ids []BlockID) {
	strictjson.EncodeSlice(e, ids, encodeBlockID)
}

func encodeBlockInput(e *strictjson.Encoder, b BlockInput) {
	e.BeginObject()
	e.Key(fieldFlags)
	b.Flags.EncodeJSON(e)
	e.Key(fieldOps)
	encodeOps(e, b.Ops)
	e.Key(fieldSuccessors)
	encodeBlockIDs(e, b.Successors)
	e.EndObject()
}

func decodeBlockInput(d *strictjson.Decoder) (BlockInput, error) {
	var input BlockInput
	err := d.Struct(blockInputSpec, func(index int) (err error) {
		switch index {
		case 0:
			input.Flags, err = decodeFlags[BlockFlag](d, blockFlagEnum)
		case 1:
			input.Ops, err = strictjson.Slice(d, decodeOp)
		default:
			input.Successors, err = strictjson.Slice(d, decodeBlockID)
		}
		return err
	})
	return input, err
}

func encodeHandlerInput(e *strictjson.Encoder, h HandlerInput) {
	e.BeginObject()
	e.Key(fieldFirstProtected)
	encodeBlockID(e, h.FirstProtected)
	e.Key(fieldHandler)
	encodeBlockID(e, h.Handler)
	e.EndObject()
}

func decodeHandlerInput(d *strictjson.Decoder) (HandlerInput, error) {
	var input HandlerInput
	err := d.Struct(handlerInputSpec, func(index int) (err error) {
		switch index {
		case 0:
			input.FirstProtected, err = decodeBlockID(d)
		default:
			input.Handler, err = decodeBlockID(d)
		}
		return err
	})
	return input, err
}

func (f FunctionInput) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldKey)
	EncodeFunctionKey(e, f.Key)
	e.Key(fieldFile)
	f.File.EncodeJSON(e)
	e.Key(fieldLineStart)
	f.LineStart.EncodeJSON(e)
	e.Key(fieldLineEnd)
	f.LineEnd.EncodeJSON(e)
	e.Key(fieldFlags)
	f.Flags.EncodeJSON(e)
	e.Key(fieldBlocks)
	strictjson.EncodeSlice(e, f.Blocks, encodeBlockInput)
	e.Key(fieldHandlers)
	strictjson.EncodeSlice(e, f.Handlers, encodeHandlerInput)
	e.EndObject()
}

func DecodeFunctionInput(d *strictjson.Decoder) (FunctionInput, error) {
	var input FunctionInput
	err := d.Struct(functionInputSpec, func(index int) (err error) {
		switch index {
		case 0:
			input.Key, err = DecodeFunctionKey(d)
		case 1:
			input.File, err = DecodeFilePath(d)
		case 2:
			input.LineStart, err = DecodeLine(d)
		case 3:
			input.LineEnd, err = DecodeLine(d)
		case 4:
			input.Flags, err = decodeFlags[FunctionFlag](d, functionFlagEnum)
		case 5:
			input.Blocks, err = strictjson.Slice(d, decodeBlockInput)
		default:
			input.Handlers, err = strictjson.Slice(d, decodeHandlerInput)
		}
		return err
	})
	return input, err
}

func (b *Block) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldID)
	encodeBlockID(e, b.id)
	e.Key(fieldOpStart)
	b.opStart.EncodeJSON(e)
	e.Key(fieldOpEnd)
	b.opEnd.EncodeJSON(e)
	e.Key(fieldLineStart)
	b.lineStart.EncodeJSON(e)
	e.Key(fieldLineEnd)
	b.lineEnd.EncodeJSON(e)
	e.Key(fieldFlags)
	b.flags.EncodeJSON(e)
	e.Key(fieldOps)
	encodeOps(e, b.ops)
	e.EndObject()
}

func decodeBlock(d *strictjson.Decoder) (Block, error) {
	var repr Block
	err := d.Struct(blockSpec, func(index int) (err error) {
		switch index {
		case 0:
			repr.id, err = decodeBlockID(d)
		case 1:
			repr.opStart, err = DecodeOpIndex(d)
		case 2:
			repr.opEnd, err = DecodeOpIndex(d)
		case 3:
			repr.lineStart, err = DecodeLine(d)
		case 4:
			repr.lineEnd, err = DecodeLine(d)
		case 5:
			repr.flags, err = decodeFlags[BlockFlag](d, blockFlagEnum)
		default:
			repr.ops, err = strictjson.Slice(d, decodeOp)
		}
		return err
	})
	if err != nil {
		return Block{}, err
	}
	block, invalid := validBlock(repr)
	if invalid != nil {
		return Block{}, d.Custom(invalid)
	}
	return block, nil
}

func validBlock(repr Block) (Block, CfgError) {
	block, err := newBlock(repr.id, repr.opStart, repr.flags, repr.ops)
	if err != nil {
		return Block{}, err
	}
	if block.opEnd != repr.opEnd {
		return Block{}, OpRangeMismatchError{Block: repr.id, OpStart: repr.opStart, OpEnd: repr.opEnd, OpCount: len(repr.ops)}
	}
	if block.lineStart != repr.lineStart || block.lineEnd != repr.lineEnd {
		return Block{}, LineRangeMismatchError{Block: repr.id, LineStart: repr.lineStart, LineEnd: repr.lineEnd}
	}
	return block, nil
}

func encodeEdge(e *strictjson.Encoder, edge Edge) {
	e.BeginObject()
	e.Key(fieldFrom)
	encodeBlockID(e, edge.From)
	e.Key(fieldTo)
	encodeBlockID(e, edge.To)
	e.Key(fieldKind)
	edge.Kind.EncodeJSON(e)
	e.EndObject()
}

func decodeEdge(d *strictjson.Decoder) (Edge, error) {
	var edge Edge
	err := d.Struct(edgeSpec, func(index int) (err error) {
		switch index {
		case 0:
			edge.From, err = decodeBlockID(d)
		case 1:
			edge.To, err = decodeBlockID(d)
		default:
			edge.Kind, err = kind.DecodeEdgeKind(d)
		}
		return err
	})
	return edge, err
}

func (l *Loop) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldHeader)
	encodeBlockID(e, l.header)
	e.Key(fieldBodyBlocks)
	encodeBlockIDs(e, l.bodyBlocks)
	e.Key(fieldKind)
	l.kind.EncodeJSON(e)
	e.EndObject()
}

func decodeLoop(d *strictjson.Decoder) (Loop, error) {
	var repr Loop
	err := d.Struct(loopSpec, func(index int) (err error) {
		switch index {
		case 0:
			repr.header, err = decodeBlockID(d)
		case 1:
			repr.bodyBlocks, err = strictjson.Slice(d, decodeBlockID)
		default:
			repr.kind, err = DecodeLoopShape(d)
		}
		return err
	})
	if err != nil {
		return Loop{}, err
	}
	found, invalid := newLoop(repr.header, repr.bodyBlocks, repr.kind)
	if invalid != nil {
		return Loop{}, d.Custom(invalid)
	}
	return found, nil
}

func (f *Function) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldKey)
	EncodeFunctionKey(e, f.key)
	e.Key(fieldFile)
	f.file.EncodeJSON(e)
	e.Key(fieldLineStart)
	f.lineStart.EncodeJSON(e)
	e.Key(fieldLineEnd)
	f.lineEnd.EncodeJSON(e)
	e.Key(fieldFlags)
	f.flags.EncodeJSON(e)
	e.Key(fieldBlocks)
	e.BeginArray()
	for index := range f.blocks {
		f.blocks[index].EncodeJSON(e)
	}
	e.EndArray()
	e.Key(fieldEdges)
	strictjson.EncodeSlice(e, f.edges, encodeEdge)
	e.Key(fieldLoops)
	e.BeginArray()
	for index := range f.loops {
		f.loops[index].EncodeJSON(e)
	}
	e.EndArray()
	e.EndObject()
}

func DecodeFunction(d *strictjson.Decoder) (Function, error) {
	var repr Function
	err := d.Struct(functionSpec, func(index int) (err error) {
		switch index {
		case 0:
			repr.key, err = DecodeFunctionKey(d)
		case 1:
			repr.file, err = DecodeFilePath(d)
		case 2:
			repr.lineStart, err = DecodeLine(d)
		case 3:
			repr.lineEnd, err = DecodeLine(d)
		case 4:
			repr.flags, err = decodeFlags[FunctionFlag](d, functionFlagEnum)
		case 5:
			repr.blocks, err = strictjson.Slice(d, decodeBlock)
		case 6:
			repr.edges, err = strictjson.Slice(d, decodeEdge)
		default:
			repr.loops, err = strictjson.Slice(d, decodeLoop)
		}
		return err
	})
	if err != nil {
		return Function{}, err
	}
	function, invalid := newFunction(repr)
	if invalid != nil {
		return Function{}, d.Custom(invalid)
	}
	return function, nil
}

func (a *Analysis) EncodeJSON(e *strictjson.Encoder) {
	e.BeginObject()
	e.Key(fieldFunction)
	a.Function.EncodeJSON(e)
	e.Key(fieldDiagnostics)
	strictjson.EncodeSlice(e, a.Diagnostics, encodeDiagnostic)
	e.EndObject()
}

func DecodeAnalysis(d *strictjson.Decoder) (Analysis, error) {
	var analysis Analysis
	err := d.Struct(analysisSpec, func(index int) (err error) {
		switch index {
		case 0:
			analysis.Function, err = DecodeFunction(d)
		default:
			analysis.Diagnostics, err = strictjson.Slice(d, decodeDiagnostic)
		}
		return err
	})
	return analysis, err
}

func encodeDiagnostic(e *strictjson.Encoder, diagnostic Diagnostic) {
	e.BeginObject()
	diagnostic.encodeJSON(e)
	e.EndObject()
}

func (u UnknownOpcode) encodeJSON(e *strictjson.Encoder) {
	e.Key(diagnosticNames[0])
	e.BeginObject()
	e.Key(fieldBlock)
	encodeBlockID(e, u.Block)
	e.Key(fieldOp)
	u.Op.EncodeJSON(e)
	e.Key(fieldRaw)
	e.Uint(uint64(u.Raw))
	e.EndObject()
}

func (u UnexpectedSuccessorCount) encodeJSON(e *strictjson.Encoder) {
	e.Key(diagnosticNames[1])
	e.BeginObject()
	e.Key(fieldBlock)
	encodeBlockID(e, u.Block)
	e.Key(fieldOpcode)
	u.Opcode.EncodeJSON(e)
	e.Key(fieldCount)
	e.Uint(uint64(u.Count))
	e.EndObject()
}

func (u UnstructuredLoop) encodeJSON(e *strictjson.Encoder) {
	e.Key(diagnosticNames[2])
	e.BeginObject()
	e.Key(fieldHeader)
	encodeBlockID(e, u.Header)
	e.EndObject()
}

func (u UnrecognizedArmChain) encodeJSON(e *strictjson.Encoder) {
	e.Key(diagnosticNames[3])
	e.BeginObject()
	e.Key(fieldBlock)
	encodeBlockID(e, u.Block)
	e.EndObject()
}

func decodeDiagnostic(d *strictjson.Decoder) (Diagnostic, error) {
	var diagnostic Diagnostic
	err := d.Tagged(diagnosticEnum, func(name string) error {
		return d.UnknownVariant(name, diagnosticNames)
	}, func(name string) error {
		index := slices.Index(diagnosticNames, name)
		if index < 0 {
			return d.UnknownVariant(name, diagnosticNames)
		}
		var err error
		diagnostic, err = diagnosticDecoders[index](d, diagnosticSpecs[index])
		return err
	})
	return diagnostic, err
}

var diagnosticDecoders = []func(*strictjson.Decoder, strictjson.Struct) (Diagnostic, error){
	func(d *strictjson.Decoder, spec strictjson.Struct) (Diagnostic, error) {
		var found UnknownOpcode
		err := d.Struct(spec, func(index int) (err error) {
			switch index {
			case 0:
				found.Block, err = decodeBlockID(d)
			case 1:
				found.Op, err = DecodeOpIndex(d)
			default:
				found.Raw, err = d.Uint8()
			}
			return err
		})
		return found, err
	},
	func(d *strictjson.Decoder, spec strictjson.Struct) (Diagnostic, error) {
		var found UnexpectedSuccessorCount
		err := d.Struct(spec, func(index int) (err error) {
			switch index {
			case 0:
				found.Block, err = decodeBlockID(d)
			case 1:
				found.Opcode, err = DecodeOpcodeJSON(d)
			default:
				var count uint64
				count, err = d.Usize()
				found.Count = int(count)
			}
			return err
		})
		return found, err
	},
	func(d *strictjson.Decoder, spec strictjson.Struct) (Diagnostic, error) {
		var found UnstructuredLoop
		err := d.Struct(spec, func(int) (err error) {
			found.Header, err = decodeBlockID(d)
			return err
		})
		return found, err
	},
	func(d *strictjson.Decoder, spec strictjson.Struct) (Diagnostic, error) {
		var found UnrecognizedArmChain
		err := d.Struct(spec, func(int) (err error) {
			found.Block, err = decodeBlockID(d)
			return err
		})
		return found, err
	},
}
