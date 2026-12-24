package mapr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mimecast/dtail/internal/mapr/funcs"
)

// Represent a parsed "set" clause, used by mapr.Query
type setCondition struct {
	lString string

	rType   fieldType
	rString string
	rFloat  float64

	// For now only text functions are supported.
	// Maybe in the future we can have typed functions too
	// so that a float input/output is possible.
	functionStack funcs.FunctionStack
}

func (sc *setCondition) String() string {
	return fmt.Sprintf("setCondition(lString:%s,rString:%s,rType:%s,functionStack:%v)",
		sc.lString, sc.rString, sc.rType.String(), sc.functionStack)
}

func makeSetConditions(tokens []token) (set []setCondition, err error) {

	parse := func(tokens []token) (setCondition, []token, error) {
		var sc setCondition

		if err := initSetConditions(&sc, tokens); err != nil {
			return sc, nil, err
		}
		if !tokens[2].isBareword {
			sc.rType = String
			return sc, tokens[3:], nil
		}

		// Seems like a quoted string? E.g.: "set $foo = `count(bar)`"
		// So don't interpret `count` as a function!
		if tokens[2].quotesStripped {
			sc.rType = Field
			return sc, tokens[3:], nil
		}

		if looksLikeFunctionCall(sc.rString) {
			functionStack, functionArg, err := funcs.NewFunctionStack(tokens[2].str)
			if err != nil {
				return sc, nil, err
			}
			sc.functionStack = functionStack
			sc.rType = FunctionStack
			sc.rString = functionArg
			return sc, tokens[3:], nil
		}

		// A plain number is a literal. Words such as inf and nan, which
		// ParseFloat accepts too, may well be field names.
		sc.rType = Field
		if isNumericLiteral(sc.rString) {
			f, err := strconv.ParseFloat(sc.rString, 64)
			if err != nil {
				return sc, nil, fmt.Errorf("parse number %q in 'set' clause: %w", sc.rString, err)
			}
			sc.rFloat = f
			sc.rType = Float
		}
		return sc, tokens[3:], nil
	}

	for len(tokens) > 0 {
		var sc setCondition
		var err error

		sc, tokens, err = parse(tokens)
		if err != nil {
			return nil, err
		}
		set = append(set, sc)
		tokens = tokensConsumeOptional(tokens, ",")
	}
	return
}

// looksLikeFunctionCall tells whether the bareword value of a set condition is
// parsed as a function call: when it has a parenthesis anywhere, not only at
// its end, so that funcs.NewFunctionStack rejects a malformed call such as
// maskdigits(id or maskdigits(id)junk instead of the parser taking it for a
// field name. A field named like that must be escaped with backticks. The
// parser (makeSetConditions) and AnalyzePartial share this rule.
func looksLikeFunctionCall(value string) bool {
	return strings.ContainsAny(value, "()")
}

func initSetConditions(sc *setCondition, tokens []token) error {
	if len(tokens) < 3 {
		return errors.New(invalidQuery + "Not enough arguments in 'set' clause")
	}

	sc.lString = tokens[0].str
	sc.rType = Field
	sc.rString = tokens[2].str

	switch {
	case tokens[1].str != "=":
		return errors.New(invalidQuery + "Unknown operation in 'set' clause: " + tokens[1].str)
	case !tokens[0].isBareword:
		return errors.New(invalidQuery + "Expected bareword at 'set' clause's lValue: " +
			tokens[0].str)
	case !strings.HasPrefix(sc.lString, "$"):
		return errors.New(invalidQuery + "Expected field variable name (starting with $) " +
			"at 'set' clause's lValue: " + tokens[0].str)
	case isEmptyName(tokens[2]):
		return errors.New(invalidQuery + "Empty field name at 'set' clause's rValue")
	}

	return nil
}
