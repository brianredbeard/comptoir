package rebac

import (
	"context"
	"fmt"
	"time"

	v1 "github.com/authzed/authzed-go/proto/authzed/api/v1"
	"github.com/authzed/authzed-go/v1"
	"github.com/authzed/grpcutil"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

var (
	checksTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "chatplatform_rebac_checks_total",
			Help: "Total ReBAC permission checks",
		},
		[]string{"result"},
	)
	checkDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "chatplatform_rebac_check_duration_seconds",
			Help:    "ReBAC check duration in seconds",
			Buckets: prometheus.DefBuckets,
		},
	)
)

// Checker defines the permission checking interface
type Checker interface {
	Check(ctx context.Context, req CheckRequest) (bool, error)
	CheckBulk(ctx context.Context, reqs []CheckRequest) ([]bool, error)
	LookupResources(ctx context.Context, req LookupRequest) (*LookupResult, error)
	LookupSubjects(ctx context.Context, req LookupRequest) ([]string, error)
	WriteRelationships(ctx context.Context, updates []RelationshipUpdate) error
	ReadRelationships(ctx context.Context, req ReadRelationshipsRequest) ([]Relationship, error)
}

// permissionsClient is the subset of the SpiceDB permissions API used by Client.
// *authzed.Client satisfies it via its embedded v1.PermissionsServiceClient, so
// the field can be swapped for a fake in tests without a live SpiceDB.
type permissionsClient interface {
	CheckPermission(ctx context.Context, in *v1.CheckPermissionRequest, opts ...grpc.CallOption) (*v1.CheckPermissionResponse, error)
	CheckBulkPermissions(ctx context.Context, in *v1.CheckBulkPermissionsRequest, opts ...grpc.CallOption) (*v1.CheckBulkPermissionsResponse, error)
	LookupResources(ctx context.Context, in *v1.LookupResourcesRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[v1.LookupResourcesResponse], error)
	LookupSubjects(ctx context.Context, in *v1.LookupSubjectsRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[v1.LookupSubjectsResponse], error)
	WriteRelationships(ctx context.Context, in *v1.WriteRelationshipsRequest, opts ...grpc.CallOption) (*v1.WriteRelationshipsResponse, error)
	ReadRelationships(ctx context.Context, in *v1.ReadRelationshipsRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[v1.ReadRelationshipsResponse], error)
}

// Client implements Checker using SpiceDB
type Client struct {
	client permissionsClient
}

// NewClient creates a new SpiceDB ReBAC client
func NewClient(endpoint, token string, insecureConn bool) (*Client, error) {
	var opts []grpc.DialOption
	if insecureConn {
		opts = append(opts,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpcutil.WithInsecureBearerToken(token),
		)
	} else {
		opts = append(opts, grpcutil.WithBearerToken(token))
	}

	client, err := authzed.NewClient(endpoint, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create SpiceDB client: %w", err)
	}

	return &Client{client: client}, nil
}

// Check verifies if a subject has a permission on a resource
func (c *Client) Check(ctx context.Context, req CheckRequest) (bool, error) {
	start := time.Now()

	resp, err := c.client.CheckPermission(ctx, &v1.CheckPermissionRequest{
		Resource: &v1.ObjectReference{
			ObjectType: req.ResourceType,
			ObjectId:   req.ResourceID,
		},
		Permission: req.Permission,
		Subject: &v1.SubjectReference{
			Object: &v1.ObjectReference{
				ObjectType: req.SubjectType,
				ObjectId:   req.SubjectID,
			},
			OptionalRelation: req.SubjectRelation,
		},
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
	})

	duration := time.Since(start).Seconds()
	checkDuration.Observe(duration)

	if err != nil {
		checksTotal.WithLabelValues("error").Inc()
		return false, fmt.Errorf("check permission: %w", err)
	}

	allowed := resp.Permissionship == v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION
	if allowed {
		checksTotal.WithLabelValues("allowed").Inc()
	} else {
		checksTotal.WithLabelValues("denied").Inc()
	}

	return allowed, nil
}

// CheckBulk performs multiple permission checks in a single SpiceDB round-trip.
// Returns a slice of boolean results corresponding to each request.
// Returns empty slice for empty or nil request slices (no error).
func (c *Client) CheckBulk(ctx context.Context, reqs []CheckRequest) ([]bool, error) {
	if len(reqs) == 0 {
		return []bool{}, nil
	}

	// Build bulk request items
	items := make([]*v1.CheckBulkPermissionsRequestItem, len(reqs))
	for i, req := range reqs {
		items[i] = &v1.CheckBulkPermissionsRequestItem{
			Resource: &v1.ObjectReference{
				ObjectType: req.ResourceType,
				ObjectId:   req.ResourceID,
			},
			Permission: req.Permission,
			Subject: &v1.SubjectReference{
				Object: &v1.ObjectReference{
					ObjectType: req.SubjectType,
					ObjectId:   req.SubjectID,
				},
				OptionalRelation: req.SubjectRelation,
			},
		}
	}

	start := time.Now()
	resp, err := c.client.CheckBulkPermissions(ctx, &v1.CheckBulkPermissionsRequest{
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
		Items: items,
	})

	duration := time.Since(start).Seconds()
	checkDuration.Observe(duration)

	if err != nil {
		checksTotal.WithLabelValues("error").Inc()
		return nil, fmt.Errorf("bulk check permission: %w", err)
	}

	// Extract results
	results := make([]bool, len(resp.Pairs))
	for i, pair := range resp.Pairs {
		// Check if this pair has an error
		if errStatus := pair.GetError(); errStatus != nil {
			checksTotal.WithLabelValues("error").Inc()
			return nil, fmt.Errorf("check %d failed: %s", i, errStatus.Message)
		}

		// Extract permission result
		item := pair.GetItem()
		if item == nil {
			checksTotal.WithLabelValues("error").Inc()
			return nil, fmt.Errorf("check %d: no result item", i)
		}

		allowed := item.Permissionship == v1.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION
		results[i] = allowed
		if allowed {
			checksTotal.WithLabelValues("allowed").Inc()
		} else {
			checksTotal.WithLabelValues("denied").Inc()
		}
	}

	return results, nil
}

// LookupResources finds resources accessible to a subject, with server-side pagination
func (c *Client) LookupResources(ctx context.Context, req LookupRequest) (*LookupResult, error) {
	lookupReq := &v1.LookupResourcesRequest{
		ResourceObjectType: req.ResourceType,
		Permission:         req.Permission,
		Subject: &v1.SubjectReference{
			Object: &v1.ObjectReference{
				ObjectType: req.SubjectType,
				ObjectId:   req.SubjectID,
			},
		},
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
	}

	if req.Limit > 0 {
		lookupReq.OptionalLimit = uint32(req.Limit)
	}
	if req.Cursor != "" {
		lookupReq.OptionalCursor = &v1.Cursor{Token: req.Cursor}
	}

	stream, err := c.client.LookupResources(ctx, lookupReq)
	if err != nil {
		return nil, fmt.Errorf("lookup resources: %w", err)
	}

	result := &LookupResult{}
	for {
		resp, err := stream.Recv()
		if err != nil {
			break
		}
		result.ResourceIDs = append(result.ResourceIDs, resp.ResourceObjectId)
		if resp.AfterResultCursor != nil {
			result.Cursor = resp.AfterResultCursor.Token
		}
	}

	return result, nil
}

// LookupSubjects finds subjects with a permission on a resource
func (c *Client) LookupSubjects(ctx context.Context, req LookupRequest) ([]string, error) {
	stream, err := c.client.LookupSubjects(ctx, &v1.LookupSubjectsRequest{
		Resource: &v1.ObjectReference{
			ObjectType: req.ResourceType,
			ObjectId:   req.SubjectID, // reusing SubjectID as ResourceID for this lookup
		},
		Permission:        req.Permission,
		SubjectObjectType: req.SubjectType,
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("lookup subjects: %w", err)
	}

	var subjects []string
	for {
		resp, err := stream.Recv()
		if err != nil {
			break
		}
		subjects = append(subjects, resp.Subject.SubjectObjectId)
	}

	return subjects, nil
}

// WriteRelationships creates or deletes SpiceDB relationship tuples
func (c *Client) WriteRelationships(ctx context.Context, updates []RelationshipUpdate) error {
	protoUpdates := make([]*v1.RelationshipUpdate, 0, len(updates))

	for _, u := range updates {
		op := v1.RelationshipUpdate_OPERATION_TOUCH
		if u.Operation == RelationshipDelete {
			op = v1.RelationshipUpdate_OPERATION_DELETE
		}

		protoUpdates = append(protoUpdates, &v1.RelationshipUpdate{
			Operation: op,
			Relationship: &v1.Relationship{
				Resource: &v1.ObjectReference{
					ObjectType: u.ResourceType,
					ObjectId:   u.ResourceID,
				},
				Relation: u.Relation,
				Subject: &v1.SubjectReference{
					Object: &v1.ObjectReference{
						ObjectType: u.SubjectType,
						ObjectId:   u.SubjectID,
					},
					OptionalRelation: u.SubjectRelation,
				},
			},
		})
	}

	_, err := c.client.WriteRelationships(ctx, &v1.WriteRelationshipsRequest{
		Updates: protoUpdates,
	})
	if err != nil {
		return fmt.Errorf("write relationships: %w", err)
	}

	return nil
}

// ReadRelationships reads all relationship tuples for a given resource
func (c *Client) ReadRelationships(ctx context.Context, req ReadRelationshipsRequest) ([]Relationship, error) {
	readReq := &v1.ReadRelationshipsRequest{
		RelationshipFilter: &v1.RelationshipFilter{
			ResourceType:       req.ResourceType,
			OptionalResourceId: req.ResourceID,
		},
		Consistency: &v1.Consistency{
			Requirement: &v1.Consistency_FullyConsistent{FullyConsistent: true},
		},
	}

	if req.Relation != "" {
		readReq.RelationshipFilter.OptionalRelation = req.Relation
	}

	stream, err := c.client.ReadRelationships(ctx, readReq)
	if err != nil {
		return nil, fmt.Errorf("read relationships: %w", err)
	}

	var relationships []Relationship
	for {
		resp, err := stream.Recv()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, fmt.Errorf("stream error: %w", err)
		}
		rel := resp.Relationship
		relationships = append(relationships, Relationship{
			ResourceType: rel.Resource.ObjectType,
			ResourceID:   rel.Resource.ObjectId,
			Relation:     rel.Relation,
			SubjectType:  rel.Subject.Object.ObjectType,
			SubjectID:    rel.Subject.Object.ObjectId,
		})
	}

	return relationships, nil
}

// Close closes the gRPC connection
func (c *Client) Close() error {
	return nil // authzed client doesn't expose Close
}
