package rpcserver

import (
	"context"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/jsonrpc"
)

// ServerSearch serves searches whose handles live only on this connection.
func (s *Server) ServerSearch() api.ServersearchService { return archiveRPC{s: s} }

type archiveRPC struct{ s *Server }

func (a archiveRPC) Search(ctx context.Context, p *api.ServersearchSearchParams) (*api.ServerSearchResult, error) {
	conn, st := jsonrpc.ConnFrom(ctx), stateFrom(ctx)
	if conn == nil || st == nil || a.s.opts.ServerSearch == nil {
		return nil, api.Unavailable("server search is not available on this connection")
	}
	return a.s.opts.ServerSearch.Search(conn.Context(), &st.search, p)
}

func (a archiveRPC) Open(ctx context.Context, p *api.ServersearchOpenParams) (*api.ServerSearchText, error) {
	st := stateFrom(ctx)
	if st == nil || a.s.opts.ServerSearch == nil {
		return nil, api.Unavailable("server search is not available on this connection")
	}
	return a.s.opts.ServerSearch.Open(&st.search, p)
}

func (a archiveRPC) Cancel(ctx context.Context, _ *api.ServersearchCancelParams) error {
	st := stateFrom(ctx)
	if st == nil || a.s.opts.ServerSearch == nil {
		return api.Unavailable("server search is not available on this connection")
	}
	st.search.Cancel()
	return nil
}
