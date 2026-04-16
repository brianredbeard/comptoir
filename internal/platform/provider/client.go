package provider

import (
	"context"
	"fmt"
	"io"

	pb "github.com/redhat/chatplatform/internal/platform/provider/gen/chatplatform/provider/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Client wraps the gRPC ProviderService client
type Client struct {
	conn   *grpc.ClientConn
	client pb.ProviderServiceClient
}

// NewClient creates a new provider gRPC client
func NewClient(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to sidecar at %s: %w", addr, err)
	}

	return &Client{
		conn:   conn,
		client: pb.NewProviderServiceClient(conn),
	}, nil
}

// ListModels returns all available models from the sidecar
func (c *Client) ListModels(ctx context.Context) ([]*pb.Model, error) {
	resp, err := c.client.ListModels(ctx, &pb.ListModelsRequest{})
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	return resp.Models, nil
}

// Chat sends a request and returns the complete response
func (c *Client) Chat(ctx context.Context, req *pb.ChatRequest) (*pb.ChatResponse, error) {
	return c.client.Chat(ctx, req)
}

// ChatStreamChunk represents a streamed chunk from the sidecar
type ChatStreamChunk struct {
	Content string
	Done    bool
	Model   string
	Usage   *pb.Usage
}

// OpenChatStream opens a streaming connection to the sidecar synchronously.
// Returns the raw gRPC stream. The caller should check this error before committing to SSE headers.
func (c *Client) OpenChatStream(ctx context.Context, req *pb.ChatStreamRequest) (pb.ProviderService_ChatStreamClient, error) {
	return c.client.ChatStream(ctx, req)
}

// ChatStream sends a request and returns a channel of streamed chunks
func (c *Client) ChatStream(ctx context.Context, req *pb.ChatStreamRequest) (<-chan ChatStreamChunk, <-chan error) {
	chunks := make(chan ChatStreamChunk, 32)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		stream, err := c.client.ChatStream(ctx, req)
		if err != nil {
			errs <- fmt.Errorf("chat stream: %w", err)
			return
		}

		for {
			chunk, err := stream.Recv()
			if err == io.EOF {
				return
			}
			if err != nil {
				errs <- fmt.Errorf("receive chunk: %w", err)
				return
			}

			sc := ChatStreamChunk{
				Content: chunk.Content,
				Done:    chunk.Done,
			}
			if chunk.Model != nil {
				sc.Model = *chunk.Model
			}
			if chunk.Usage != nil {
				sc.Usage = chunk.Usage
			}

			chunks <- sc
		}
	}()

	return chunks, errs
}

// Close closes the gRPC connection
func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
