package workflow

import ns "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes"

func (g *Graph) StripForPersistence() {
	if g == nil {
		return
	}
	for _, n := range g.Nodes {
		ns.StripNodeIconSvg(n)
	}
}

func (g *Graph) HydratePresentationIcons() {
	if g == nil {
		return
	}
	for _, n := range g.Nodes {
		ns.HydrateNodeIconSvg(n)
	}
}
