package bot

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEveryStepHasABehaviour fails when a step constant is added to state.go
// without a case in behaviourOf, or with an incomplete behaviour.
func TestEveryStepHasABehaviour(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "state.go", nil, 0)
	require.NoError(t, err)
	steps := map[string]string{} // constant name -> value
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || !strings.HasPrefix(spec.Names[0].Name, "step") {
			return true
		}
		value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
		require.NoError(t, err)
		steps[spec.Names[0].Name] = value
		return true
	})
	require.NotEmpty(t, steps)

	for name, step := range steps {
		b := behaviourOf(step)
		assert.NotNil(t, b.view, "%s has no view", name)
		assert.True(t, b.onButton != nil || b.onInput != nil, "%s cannot be answered", name)
	}
}
