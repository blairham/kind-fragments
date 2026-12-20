// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package server is the source plugin kind-compose talks to: Inspect and
// Render over the contract in kind-compose's proto/kindcompose/source/v1.
package server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/blairham/kind-compose/pkg/plugin/sourcev1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/blairham/kind-fragments/internal/manifest"
	"github.com/blairham/kind-fragments/internal/render"
)

// Server answers kind-compose.
type Server struct {
	sourcev1.UnimplementedSourcePluginServer
}

// Inspect describes one fragment's inputs, features and outputs.
func (Server) Inspect(_ context.Context, r *sourcev1.InspectRequest) (*sourcev1.InspectResponse, error) {
	f, err := manifest.Open(r.GetFragment().GetLayer())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%s %s: %v",
			r.GetFragment().GetAddress(), r.GetFragment().GetVersion(), err)
	}
	return Describe(f.Manifest)
}

// Describe is what Inspect answers for m.
func Describe(m manifest.Manifest) (*sourcev1.InspectResponse, error) {
	resp := &sourcev1.InspectResponse{}
	for _, n := range slices.Sorted(maps.Keys(m.Inputs)) {
		in := m.Inputs[n]
		var def []byte
		if in.Default != nil {
			var err error
			if def, err = json.Marshal(in.Default); err != nil {
				return nil, err
			}
		}
		resp.Inputs = append(resp.Inputs, &sourcev1.Input{
			Name: n, Type: in.Type, DefaultJson: def, Description: in.Description, Required: in.Required,
		})
	}
	for _, n := range slices.Sorted(maps.Keys(m.Features)) {
		ft := m.Features[n]
		resp.Features = append(resp.Features, &sourcev1.Feature{Name: n, On: ft.On, Description: ft.Description})
	}
	for _, n := range slices.Sorted(maps.Keys(m.Outputs)) {
		resp.Outputs = append(resp.Outputs, &sourcev1.Output{Name: n, Description: m.Outputs[n].Description})
	}
	return resp, nil
}

// Render renders the project's fragments.
func (Server) Render(_ context.Context, r *sourcev1.RenderRequest) (*sourcev1.RenderResponse, error) {
	resp, err := render.Render(r, manifest.Open)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return resp, nil
}
