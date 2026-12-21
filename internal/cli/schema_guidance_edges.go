package cli

// schemaGuidanceEdges lists every published next edge. The source key is a
// catalog command ID; command may append flags. Edges required by a recipe pair
// are included even when they are not otherwise documented.
var schemaGuidanceEdges = concatSchemaGuidanceEdges(
	schemaGuidanceDiscoveryEdges,
	schemaGuidanceBrowserEdges,
	schemaGuidanceOperationEdges,
)

func concatSchemaGuidanceEdges(groups ...[]schemaGuidanceEdge) []schemaGuidanceEdge {
	total := 0
	for _, group := range groups {
		total += len(group)
	}
	edges := make([]schemaGuidanceEdge, 0, total)
	for _, group := range groups {
		edges = append(edges, group...)
	}
	return edges
}
