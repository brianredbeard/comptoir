package provider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"time"

	ragpb "github.com/redhat/chatplatform/internal/platform/provider/gen/ragv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// RAGClient wraps the gRPC RAGService client
type RAGClient struct {
	conn   *grpc.ClientConn
	client ragpb.RAGServiceClient
}

// RAGClientOptions configures sidecar authentication/transport (N1).
type RAGClientOptions struct {
	AuthToken   string // shared secret sent as x-sidecar-token
	TLSCAFile   string // server CA (enables TLS)
	TLSCertFile string // client cert (enables mTLS)
	TLSKeyFile  string // client key
}

// tokenCreds sends the shared-secret token as gRPC metadata on every RPC.
type tokenCreds struct {
	token         string
	requireSecure bool
}

func (t tokenCreds) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-sidecar-token": t.token}, nil
}
func (t tokenCreds) RequireTransportSecurity() bool { return t.requireSecure }

// NewRAGClient creates a new RAG gRPC client with its own connection.
func NewRAGClient(addr string, opts RAGClientOptions) (*RAGClient, error) {
	dialOpts := []grpc.DialOption{}

	// Transport security: TLS/mTLS when a CA is configured, else insecure.
	tlsEnabled := opts.TLSCAFile != ""
	if tlsEnabled {
		caPEM, err := os.ReadFile(opts.TLSCAFile)
		if err != nil {
			return nil, fmt.Errorf("read sidecar TLS CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, fmt.Errorf("invalid sidecar TLS CA in %s", opts.TLSCAFile)
		}
		tlsCfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		if opts.TLSCertFile != "" && opts.TLSKeyFile != "" {
			cert, err := tls.LoadX509KeyPair(opts.TLSCertFile, opts.TLSKeyFile)
			if err != nil {
				return nil, fmt.Errorf("load sidecar client cert: %w", err)
			}
			tlsCfg.Certificates = []tls.Certificate{cert} // mTLS
		}
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	} else {
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}

	// App-level shared-secret token.
	if opts.AuthToken != "" {
		dialOpts = append(dialOpts, grpc.WithPerRPCCredentials(tokenCreds{token: opts.AuthToken, requireSecure: tlsEnabled}))
	}

	conn, err := grpc.NewClient(addr, dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RAG sidecar at %s: %w", addr, err)
	}

	return &RAGClient{
		conn:   conn,
		client: ragpb.NewRAGServiceClient(conn),
	}, nil
}

// Close closes the gRPC connection
func (r *RAGClient) Close() error {
	if r.conn != nil {
		return r.conn.Close()
	}
	return nil
}

// IsHealthy returns true if the RAG sidecar's gRPC health service reports SERVING
func (r *RAGClient) IsHealthy() bool {
	if r.conn == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	healthClient := healthpb.NewHealthClient(r.conn)
	resp, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{
		Service: "chatplatform.rag.v1.RAGService",
	})
	if err != nil {
		return false
	}
	return resp.Status == healthpb.HealthCheckResponse_SERVING
}

// IngestDocument sends a document for ingestion (chunk, embed, store)
func (r *RAGClient) IngestDocument(ctx context.Context, documentID, filename string, content []byte, mimeType string) (int32, error) {
	resp, err := r.client.IngestDocument(ctx, &ragpb.IngestDocumentRequest{
		DocumentId: documentID,
		Filename:   filename,
		Content:    content,
		MimeType:   mimeType,
	})
	if err != nil {
		return 0, fmt.Errorf("ingest document: %w", err)
	}
	return resp.ChunkCount, nil
}

// RetrievedChunk represents a chunk returned from retrieval
type RetrievedChunk struct {
	DocumentID string
	ChunkIndex int32
	Content    string
	Score      float32
	Filename   string
}

// Retrieve finds relevant chunks for a query.
// If focusedDocIDs is non-empty, they are sent to the sidecar for server-side filtering.
func (r *RAGClient) Retrieve(ctx context.Context, query string, limit int32, workspaceID string, focusedDocIDs []string) ([]RetrievedChunk, error) {
	req := &ragpb.RetrieveRequest{
		Query: query,
		Limit: limit,
	}
	if workspaceID != "" {
		req.WorkspaceId = &workspaceID
	}
	// Server-side filtering by document IDs (prevents post-limit filtering misses)
	if len(focusedDocIDs) > 0 {
		req.DocumentIds = focusedDocIDs
	}

	resp, err := r.client.Retrieve(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("retrieve: %w", err)
	}

	// Convert response chunks to Go structs (no client-side filtering needed anymore)
	chunks := make([]RetrievedChunk, 0, len(resp.Chunks))
	for _, c := range resp.Chunks {
		chunks = append(chunks, RetrievedChunk{
			DocumentID: c.DocumentId,
			ChunkIndex: c.ChunkIndex,
			Content:    c.Content,
			Score:      c.Score,
			Filename:   c.Filename,
		})
	}
	return chunks, nil
}
