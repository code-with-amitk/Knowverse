package ingestion

import (
	"context"
	"errors"
	"fmt"

	"github.com/code-with-amitk/knowverse/internal/domain"
)

type StaticCredentialResolver struct {
	values map[string]string
}

func NewStaticCredentialResolver(values map[string]string) *StaticCredentialResolver {
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return &StaticCredentialResolver{values: copied}
}

func (r *StaticCredentialResolver) Resolve(ctx context.Context, scope domain.Scope, credentialRef string) (string, error) {
	if err := scope.Validate(true); err != nil {
		return "", err
	}
	value, ok := r.values[scope.TenantID+"/"+scope.WorkspaceID+"/"+credentialRef]
	if !ok {
		value, ok = r.values[credentialRef]
	}
	if !ok {
		return "", errors.New("credential reference not resolved")
	}
	return value, nil
}

type DirectUploadConnector struct {
	store ObjectStore
}

func NewDirectUploadConnector(store ObjectStore) *DirectUploadConnector {
	return &DirectUploadConnector{store: store}
}

func (c *DirectUploadConnector) Type() string { return "direct_upload" }

func (c *DirectUploadConnector) ValidateCredential(ctx context.Context, scope domain.Scope, credentialRef string) error {
	return scope.Validate(true)
}

func (c *DirectUploadConnector) Sync(ctx context.Context, scope domain.Scope, sourceID, cursor string) (SyncResult, error) {
	if err := scope.Validate(true); err != nil {
		return SyncResult{}, err
	}
	return SyncResult{NextCursor: fmt.Sprintf("direct:%s", sourceID)}, nil
}

func (c *DirectUploadConnector) Fetch(ctx context.Context, scope domain.Scope, change SourceChange) (Artifact, error) {
	if err := scope.Validate(true); err != nil {
		return Artifact{}, err
	}
	if change.ArtifactKey == "" {
		return Artifact{}, errors.New("direct upload artifact key is required")
	}
	content, err := c.store.Get(ctx, scope, change.ArtifactKey)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{
		ObjectKey: change.ArtifactKey,
		MIMEType:  change.MIMEType,
		SHA256:    sha256Hex(content),
		SizeBytes: int64(len(content)),
		Metadata:  change.Metadata,
	}, nil
}

func (c *DirectUploadConnector) Delete(ctx context.Context, scope domain.Scope, change SourceChange) error {
	if err := scope.Validate(true); err != nil {
		return err
	}
	if change.ArtifactKey != "" {
		return c.store.Delete(ctx, scope, change.ArtifactKey)
	}
	return nil
}

type InitialConnector struct {
	connectorType string
}

func NewInitialConnector(connectorType string) (*InitialConnector, error) {
	allowed := map[string]bool{
		"google_drive": true, "gmail": true, "slack": true,
		"confluence": true, "github": true, "postgresql": true,
		"mysql": true, "rest_api": true,
	}
	if !allowed[connectorType] {
		return nil, fmt.Errorf("unsupported initial connector %q", connectorType)
	}
	return &InitialConnector{connectorType: connectorType}, nil
}

func (c *InitialConnector) Type() string { return c.connectorType }

func (c *InitialConnector) ValidateCredential(ctx context.Context, scope domain.Scope, credentialRef string) error {
	if err := scope.Validate(true); err != nil {
		return err
	}
	if credentialRef == "" {
		return errors.New("credential reference is required")
	}
	return nil
}

func (c *InitialConnector) Sync(ctx context.Context, scope domain.Scope, sourceID, cursor string) (SyncResult, error) {
	return SyncResult{}, fmt.Errorf("connector %q requires provider implementation", c.connectorType)
}

func (c *InitialConnector) Fetch(ctx context.Context, scope domain.Scope, change SourceChange) (Artifact, error) {
	return Artifact{}, fmt.Errorf("connector %q requires provider implementation", c.connectorType)
}

func (c *InitialConnector) Delete(ctx context.Context, scope domain.Scope, change SourceChange) error {
	return fmt.Errorf("connector %q requires provider implementation", c.connectorType)
}
