package cfg

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/quote"
	"github.com/stubbedev/opcov/internal/strictjson"
)

type PHPVersion uint8

const (
	PHP84 PHPVersion = iota
	PHP85
	PHP86
	phpVersionCount
)

const (
	NewestPHPVersion      = PHP86
	versionIDPerMinor     = 100
	php84VersionID        = 80400
	php85VersionID        = 80500
	php86VersionID        = 80600
	php84ModuleAPI        = 20240924
	php85ModuleAPI        = 20250925
	php86ModuleAPI        = 20261112
	php84Name             = "8.4"
	php85Name             = "8.5"
	php86Name             = "8.6"
	errUnsupportedVersion = "unsupported PHP version %s"
)

type phpVersionSpec struct {
	id        uint32
	moduleAPI uint32
	name      string
}

var phpVersions = [phpVersionCount]phpVersionSpec{
	PHP84: {php84VersionID, php84ModuleAPI, php84Name},
	PHP85: {php85VersionID, php85ModuleAPI, php85Name},
	PHP86: {php86VersionID, php86ModuleAPI, php86Name},
}

func PHPVersions() []PHPVersion {
	return []PHPVersion{PHP84, PHP85, PHP86}
}

func (v PHPVersion) VersionID() uint32 {
	return phpVersions[v].id
}

func (v PHPVersion) ModuleAPI() uint32 {
	return phpVersions[v].moduleAPI
}

func (v PHPVersion) String() string {
	return phpVersions[v].name
}

func PHPVersionFromVersionID(versionID uint32) (PHPVersion, bool) {
	for version := range phpVersionCount {
		if version.VersionID()/versionIDPerMinor == versionID/versionIDPerMinor {
			return version, true
		}
	}
	return 0, false
}

func PHPVersionFromModuleAPI(moduleAPI uint32) (PHPVersion, bool) {
	for version := range phpVersionCount {
		if version.ModuleAPI() == moduleAPI {
			return version, true
		}
	}
	return 0, false
}

type UnsupportedPHPVersionError struct {
	Text string
}

func (e *UnsupportedPHPVersionError) Error() string {
	return fmt.Sprintf(errUnsupportedVersion, quote.Debug(e.Text))
}

func ParsePHPVersion(text string) (PHPVersion, error) {
	for version := range phpVersionCount {
		if version.String() == text {
			return version, nil
		}
	}
	return 0, &UnsupportedPHPVersionError{Text: text}
}

func (v PHPVersion) EncodeJSON(e *strictjson.Encoder) {
	e.String(v.String())
}

func DecodePHPVersion(d *strictjson.Decoder) (PHPVersion, error) {
	text, err := d.String()
	if err != nil {
		return 0, err
	}
	version, err := ParsePHPVersion(text)
	if err != nil {
		return 0, d.Custom(err)
	}
	return version, nil
}

type Opcode uint16

const (
	OpcodeNop Opcode = iota
	OpcodeAdd
	OpcodeSub
	OpcodeMul
	OpcodeDiv
	OpcodeMod
	OpcodeSl
	OpcodeSr
	OpcodeConcat
	OpcodeBwOr
	OpcodeBwAnd
	OpcodeBwXor
	OpcodePow
	OpcodeBwNot
	OpcodeBoolNot
	OpcodeBoolXor
	OpcodeIsIdentical
	OpcodeIsNotIdentical
	OpcodeIsEqual
	OpcodeIsNotEqual
	OpcodeIsSmaller
	OpcodeIsSmallerOrEqual
	OpcodeAssign
	OpcodeAssignDim
	OpcodeAssignObj
	OpcodeAssignStaticProp
	OpcodeAssignOp
	OpcodeAssignDimOp
	OpcodeAssignObjOp
	OpcodeAssignStaticPropOp
	OpcodeAssignRef
	OpcodeQmAssign
	OpcodeAssignObjRef
	OpcodeAssignStaticPropRef
	OpcodePreInc
	OpcodePreDec
	OpcodePostInc
	OpcodePostDec
	OpcodePreIncStaticProp
	OpcodePreDecStaticProp
	OpcodePostIncStaticProp
	OpcodePostDecStaticProp
	OpcodeJmp
	OpcodeJmpz
	OpcodeJmpnz
	OpcodeJmpzEx
	OpcodeJmpnzEx
	OpcodeCase
	OpcodeCheckVar
	OpcodeSendVarNoRefEx
	OpcodeCast
	OpcodeBool
	OpcodeFastConcat
	OpcodeRopeInit
	OpcodeRopeAdd
	OpcodeRopeEnd
	OpcodeBeginSilence
	OpcodeEndSilence
	OpcodeInitFcallByName
	OpcodeDoFcall
	OpcodeInitFcall
	OpcodeReturn
	OpcodeRecv
	OpcodeRecvInit
	OpcodeSendVal
	OpcodeSendVarEx
	OpcodeSendRef
	OpcodeNew
	OpcodeInitNsFcallByName
	OpcodeFree
	OpcodeInitArray
	OpcodeAddArrayElement
	OpcodeIncludeOrEval
	OpcodeUnsetVar
	OpcodeUnsetDim
	OpcodeUnsetObj
	OpcodeFeResetR
	OpcodeFeFetchR
	OpcodeFetchR
	OpcodeFetchDimR
	OpcodeFetchObjR
	OpcodeFetchW
	OpcodeFetchDimW
	OpcodeFetchObjW
	OpcodeFetchRw
	OpcodeFetchDimRw
	OpcodeFetchObjRw
	OpcodeFetchIs
	OpcodeFetchDimIs
	OpcodeFetchObjIs
	OpcodeFetchFuncArg
	OpcodeFetchDimFuncArg
	OpcodeFetchObjFuncArg
	OpcodeFetchUnset
	OpcodeFetchDimUnset
	OpcodeFetchObjUnset
	OpcodeFetchListR
	OpcodeFetchConstant
	OpcodeCheckFuncArg
	OpcodeExtStmt
	OpcodeExtFcallBegin
	OpcodeExtFcallEnd
	OpcodeExtNop
	OpcodeTicks
	OpcodeSendVarNoRef
	OpcodeCatch
	OpcodeThrow
	OpcodeFetchClass
	OpcodeClone
	OpcodeReturnByRef
	OpcodeInitMethodCall
	OpcodeInitStaticMethodCall
	OpcodeIssetIsemptyVar
	OpcodeIssetIsemptyDimObj
	OpcodeSendValEx
	OpcodeSendVar
	OpcodeInitUserCall
	OpcodeSendArray
	OpcodeSendUser
	OpcodeStrlen
	OpcodeDefined
	OpcodeTypeCheck
	OpcodeVerifyReturnType
	OpcodeFeResetRw
	OpcodeFeFetchRw
	OpcodeFeFree
	OpcodeInitDynamicCall
	OpcodeDoIcall
	OpcodeDoUcall
	OpcodeDoFcallByName
	OpcodePreIncObj
	OpcodePreDecObj
	OpcodePostIncObj
	OpcodePostDecObj
	OpcodeEcho
	OpcodeOpData
	OpcodeInstanceof
	OpcodeGeneratorCreate
	OpcodeMakeRef
	OpcodeDeclareFunction
	OpcodeDeclareLambdaFunction
	OpcodeDeclareConst
	OpcodeDeclareClass
	OpcodeDeclareClassDelayed
	OpcodeDeclareAnonClass
	OpcodeAddArrayUnpack
	OpcodeIssetIsemptyPropObj
	OpcodeHandleException
	OpcodeUserOpcode
	OpcodeAssertCheck
	OpcodeJmpSet
	OpcodeUnsetCv
	OpcodeIssetIsemptyCv
	OpcodeFetchListW
	OpcodeSeparate
	OpcodeFetchClassName
	OpcodeCallTrampoline
	OpcodeDiscardException
	OpcodeYield
	OpcodeGeneratorReturn
	OpcodeFastCall
	OpcodeFastRet
	OpcodeRecvVariadic
	OpcodeSendUnpack
	OpcodeYieldFrom
	OpcodeCopyTmp
	OpcodeBindGlobal
	OpcodeCoalesce
	OpcodeSpaceship
	OpcodeFuncNumArgs
	OpcodeFuncGetArgs
	OpcodeFetchStaticPropR
	OpcodeFetchStaticPropW
	OpcodeFetchStaticPropRw
	OpcodeFetchStaticPropIs
	OpcodeFetchStaticPropFuncArg
	OpcodeFetchStaticPropUnset
	OpcodeUnsetStaticProp
	OpcodeIssetIsemptyStaticProp
	OpcodeFetchClassConstant
	OpcodeBindLexical
	OpcodeBindStatic
	OpcodeFetchThis
	OpcodeSendFuncArg
	OpcodeIssetIsemptyThis
	OpcodeSwitchLong
	OpcodeSwitchString
	OpcodeInArray
	OpcodeCount
	OpcodeGetClass
	OpcodeGetCalledClass
	OpcodeGetType
	OpcodeArrayKeyExists
	OpcodeMatch
	OpcodeCaseStrict
	OpcodeMatchError
	OpcodeJmpNull
	OpcodeCheckUndefArgs
	OpcodeFetchGlobals
	OpcodeVerifyNeverType
	OpcodeCallableConvert
	OpcodeBindInitStaticOrJmp
	OpcodeFramelessIcall0
	OpcodeFramelessIcall1
	OpcodeFramelessIcall2
	OpcodeFramelessIcall3
	OpcodeJmpFrameless
	OpcodeInitParentPropertyHookCall
	OpcodeDeclareAttributedConst
	OpcodeTypeAssert
	OpcodeCallableConvertPartial
	OpcodeSendPlaceholder
	opcodeCount
)

const (
	opcodeUnknown       Opcode = 0x100
	opcodeNumbers              = 214
	opcodeGapFirst             = 45
	opcodeGapSecond            = 79
	opcodeNameList             = "Nop Add Sub Mul Div Mod Sl Sr Concat BwOr BwAnd BwXor Pow BwNot BoolNot BoolXor IsIdentical IsNotIdentical IsEqual IsNotEqual IsSmaller IsSmallerOrEqual Assign AssignDim AssignObj AssignStaticProp AssignOp AssignDimOp AssignObjOp AssignStaticPropOp AssignRef QmAssign AssignObjRef AssignStaticPropRef PreInc PreDec PostInc PostDec PreIncStaticProp PreDecStaticProp PostIncStaticProp PostDecStaticProp Jmp Jmpz Jmpnz JmpzEx JmpnzEx Case CheckVar SendVarNoRefEx Cast Bool FastConcat RopeInit RopeAdd RopeEnd BeginSilence EndSilence InitFcallByName DoFcall InitFcall Return Recv RecvInit SendVal SendVarEx SendRef New InitNsFcallByName Free InitArray AddArrayElement IncludeOrEval UnsetVar UnsetDim UnsetObj FeResetR FeFetchR FetchR FetchDimR FetchObjR FetchW FetchDimW FetchObjW FetchRw FetchDimRw FetchObjRw FetchIs FetchDimIs FetchObjIs FetchFuncArg FetchDimFuncArg FetchObjFuncArg FetchUnset FetchDimUnset FetchObjUnset FetchListR FetchConstant CheckFuncArg ExtStmt ExtFcallBegin ExtFcallEnd ExtNop Ticks SendVarNoRef Catch Throw FetchClass Clone ReturnByRef InitMethodCall InitStaticMethodCall IssetIsemptyVar IssetIsemptyDimObj SendValEx SendVar InitUserCall SendArray SendUser Strlen Defined TypeCheck VerifyReturnType FeResetRw FeFetchRw FeFree InitDynamicCall DoIcall DoUcall DoFcallByName PreIncObj PreDecObj PostIncObj PostDecObj Echo OpData Instanceof GeneratorCreate MakeRef DeclareFunction DeclareLambdaFunction DeclareConst DeclareClass DeclareClassDelayed DeclareAnonClass AddArrayUnpack IssetIsemptyPropObj HandleException UserOpcode AssertCheck JmpSet UnsetCv IssetIsemptyCv FetchListW Separate FetchClassName CallTrampoline DiscardException Yield GeneratorReturn FastCall FastRet RecvVariadic SendUnpack YieldFrom CopyTmp BindGlobal Coalesce Spaceship FuncNumArgs FuncGetArgs FetchStaticPropR FetchStaticPropW FetchStaticPropRw FetchStaticPropIs FetchStaticPropFuncArg FetchStaticPropUnset UnsetStaticProp IssetIsemptyStaticProp FetchClassConstant BindLexical BindStatic FetchThis SendFuncArg IssetIsemptyThis SwitchLong SwitchString InArray Count GetClass GetCalledClass GetType ArrayKeyExists Match CaseStrict MatchError JmpNull CheckUndefArgs FetchGlobals VerifyNeverType CallableConvert BindInitStaticOrJmp FramelessIcall0 FramelessIcall1 FramelessIcall2 FramelessIcall3 JmpFrameless InitParentPropertyHookCall DeclareAttributedConst TypeAssert CallableConvertPartial SendPlaceholder"
	opcodeEnum                 = "Opcode"
	unknownOpcodeName          = "Unknown"
	unknownOpcodeTag           = "UNKNOWN"
	opcodeWordSeparator        = '_'
	argumentOpen               = "("
	argumentClose              = ")"
)

var (
	opcodeNames       = strings.Fields(opcodeNameList)
	opcodeEngineNames = engineNames(opcodeNames)
	opcodeVariants    = append(slices.Clone(opcodeEngineNames), unknownOpcodeTag)
	opcodeByNumber    = numberedOpcodes()
	opcodeSince       = map[Opcode]PHPVersion{
		OpcodeDeclareAttributedConst: PHP85,
		OpcodeTypeAssert:             PHP86,
		OpcodeCallableConvertPartial: PHP86,
		OpcodeSendPlaceholder:        PHP86,
	}
)

func engineNames(names []string) []string {
	engine := make([]string, len(names))
	for i, name := range names {
		var out strings.Builder
		for j := range len(name) {
			c := name[j]
			if j > 0 && (isUpper(c) || (isDigit(c) && !isDigit(name[j-1]))) {
				out.WriteByte(opcodeWordSeparator)
			}
			out.WriteByte(toUpper(c))
		}
		engine[i] = out.String()
	}
	return engine
}

func isUpper(c byte) bool {
	return c >= upperA && c <= upperZ
}

func toUpper(c byte) byte {
	if c >= lowerA && c <= lowerZ {
		return c - lowerA + upperA
	}
	return c
}

func numberedOpcodes() [opcodeNumbers]Opcode {
	var table [opcodeNumbers]Opcode
	next := Opcode(0)
	for number := range opcodeNumbers {
		if number == opcodeGapFirst || number == opcodeGapSecond {
			table[number] = OpcodeUnknown(uint8(number))
			continue
		}
		table[number] = next
		next++
	}
	return table
}

func OpcodeUnknown(raw uint8) Opcode {
	return opcodeUnknown + Opcode(raw)
}

func (o Opcode) Unknown() (uint8, bool) {
	return uint8(o - opcodeUnknown), o >= opcodeUnknown
}

func DecodeOpcode(version PHPVersion, raw uint8) Opcode {
	if int(raw) >= opcodeNumbers {
		return OpcodeUnknown(raw)
	}
	opcode := opcodeByNumber[raw]
	if since, introduced := opcodeSince[opcode]; introduced && since > version {
		return OpcodeUnknown(raw)
	}
	return opcode
}

func (o Opcode) String() string {
	if raw, unknown := o.Unknown(); unknown {
		return unknownOpcodeName + argumentOpen + strconv.FormatUint(uint64(raw), decimalBase) + argumentClose
	}
	return opcodeNames[o]
}

func (o Opcode) EngineName() string {
	if _, unknown := o.Unknown(); unknown {
		return unknownOpcodeTag
	}
	return opcodeEngineNames[o]
}

func (o Opcode) EncodeJSON(e *strictjson.Encoder) {
	if raw, unknown := o.Unknown(); unknown {
		e.BeginObject()
		e.Key(unknownOpcodeTag)
		e.Uint(uint64(raw))
		e.EndObject()
		return
	}
	e.String(o.EngineName())
}

func DecodeOpcodeJSON(d *strictjson.Decoder) (Opcode, error) {
	var opcode Opcode
	err := d.Tagged(opcodeEnum, func(name string) error {
		index := slices.Index(opcodeEngineNames, name)
		if index < 0 {
			return d.UnknownVariant(name, opcodeVariants)
		}
		opcode = Opcode(index)
		return nil
	}, func(name string) error {
		if name != unknownOpcodeTag {
			return d.UnknownVariant(name, opcodeVariants)
		}
		raw, err := d.Uint8()
		opcode = OpcodeUnknown(raw)
		return err
	})
	return opcode, err
}
