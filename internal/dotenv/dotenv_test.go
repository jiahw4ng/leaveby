package dotenv_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/dotenv"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# a comment\n\nPLAIN=one\nexport EXPORTED=two\nDOUBLE=\"three four\"\nSINGLE='five'\nSPACED = six \nNOEQUALS\nALREADY=file\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	t.Setenv("ALREADY", "env")
	for _, k := range []string{"PLAIN", "EXPORTED", "DOUBLE", "SINGLE", "SPACED"} {
		t.Setenv(k, "") // registers cleanup
		require.NoError(t, os.Unsetenv(k))
	}

	require.NoError(t, dotenv.Load(path))
	for k, want := range map[string]string{
		"PLAIN": "one", "EXPORTED": "two", "DOUBLE": "three four", "SINGLE": "five", "SPACED": "six",
		"ALREADY": "env", // the environment wins
	} {
		require.Equal(t, want, os.Getenv(k), k)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	require.NoError(t, dotenv.Load(filepath.Join(t.TempDir(), "none")))
}
