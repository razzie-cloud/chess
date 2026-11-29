package game

import "fmt"

// InputError describes a validation failure safe to present with its arguments.
// Format is the English source message, also used by the command-line tools.
type InputError struct {
	Format string
	Args   []any
	cause  error
}

func (e *InputError) Error() string { return fmt.Sprintf(e.Format, e.Args...) }
func (e *InputError) Unwrap() error { return e.cause }

// EndReason identifies an argument whose display text is locale-dependent.
type EndReason string

func inputError(format string, args ...any) *InputError {
	return &InputError{Format: format, Args: args}
}

func wrapInputError(cause error, format string, args ...any) *InputError {
	return &InputError{Format: format, Args: append(args, cause), cause: cause}
}
