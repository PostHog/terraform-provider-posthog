package httpclient

import "context"

// ManagedReadHeader tells PostHog that a GET must not mark the object as managed by Terraform.
// PostHog marks an alert as Terraform-managed when the provider reads it, so the UI can say so.
// A read made while importing must not, because the import may only be planned and never applied.
const ManagedReadHeader = "X-PostHog-Managed-Read"

// ManagedReadSkip is the only value ManagedReadHeader takes.
const ManagedReadSkip = "skip"

type managedReadSkipKey struct{}

// WithManagedReadSkip returns a context whose GET requests carry ManagedReadHeader. Other methods
// are unchanged: PostHog marks an object Terraform-managed on every write.
func WithManagedReadSkip(ctx context.Context) context.Context {
	return context.WithValue(ctx, managedReadSkipKey{}, true)
}

func managedReadSkip(ctx context.Context) bool {
	skip, _ := ctx.Value(managedReadSkipKey{}).(bool)
	return skip
}
