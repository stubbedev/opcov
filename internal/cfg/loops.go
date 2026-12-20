package cfg

import (
	"cmp"
	"slices"
)

type naturalLoop struct {
	header BlockID
	body   []BlockID
}

type ordered struct {
	blocks       []int
	successors   [][]int
	predecessors [][]int
}

const unnumbered = -1

func checkHandlers(blockCount int, handlers []HandlerInput) CfgError {
	for _, handler := range handlers {
		if uint64(handler.Handler) >= uint64(blockCount) {
			return HandlerBlockMissingError{Handler: handler.Handler}
		}
		if handler.FirstProtected > handler.Handler {
			return HandlerBeforeProtectedError(handler)
		}
	}
	return nil
}

func hasRetreatingEdge(nodes []node) bool {
	for _, current := range nodes {
		if !current.block.IsReachable() {
			continue
		}
		for _, to := range current.successors {
			if to <= current.block.id {
				return true
			}
		}
	}
	return false
}

func flowGraph(nodes []node, handlers []HandlerInput) [][]BlockID {
	graph := make([][]BlockID, len(nodes))
	for index, current := range nodes {
		if current.block.IsReachable() {
			graph[index] = slices.Clone(current.successors)
		}
	}
	for _, handler := range handlers {
		for index, current := range nodes {
			id := current.block.id
			if current.block.IsReachable() && id >= handler.FirstProtected && id < handler.Handler {
				graph[index] = append(graph[index], handler.Handler)
			}
		}
	}
	return graph
}

type frame struct {
	block int
	next  int
}

func reversePostorder(graph [][]BlockID) ordered {
	visited := make([]bool, len(graph))
	postorder := make([]int, 0, len(graph))
	var stack []frame
	if len(graph) > 0 {
		visited[0] = true
		stack = append(stack, frame{})
	}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		current := top.block
		if top.next >= len(graph[current]) {
			postorder = append(postorder, current)
			stack = stack[:len(stack)-1]
			continue
		}
		successor := uint64(graph[current][top.next])
		top.next++
		if successor < uint64(len(visited)) && !visited[successor] {
			visited[successor] = true
			stack = append(stack, frame{block: int(successor)})
		}
	}
	slices.Reverse(postorder)
	number := make([]int, len(graph))
	for index := range number {
		number[index] = unnumbered
	}
	for position, block := range postorder {
		number[block] = position
	}
	successors := make([][]int, len(postorder))
	for position, block := range postorder {
		for _, successor := range graph[block] {
			if uint64(successor) < uint64(len(number)) && number[successor] != unnumbered {
				successors[position] = append(successors[position], number[successor])
			}
		}
	}
	predecessors := make([][]int, len(successors))
	for from, targets := range successors {
		for _, to := range targets {
			predecessors[to] = append(predecessors[to], from)
		}
	}
	return ordered{blocks: postorder, successors: successors, predecessors: predecessors}
}

func intersect(idom []int, left, right int) (int, bool) {
	for left != right {
		for left > right {
			if idom[left] == unnumbered {
				return 0, false
			}
			left = idom[left]
		}
		for right > left {
			if idom[right] == unnumbered {
				return 0, false
			}
			right = idom[right]
		}
	}
	return left, true
}

func immediateDominators(predecessors [][]int) []int {
	idom := make([]int, len(predecessors))
	for index := range idom {
		idom[index] = unnumbered
	}
	if len(idom) > 0 {
		idom[0] = 0
	}
	for changed := true; changed; {
		changed = false
		for block := 1; block < len(predecessors); block++ {
			found, ok := unnumbered, false
			for _, source := range predecessors[block] {
				if idom[source] == unnumbered {
					continue
				}
				if !ok {
					found, ok = source, true
					continue
				}
				if found, ok = intersect(idom, found, source); !ok {
					break
				}
			}
			if ok && idom[block] != found {
				idom[block] = found
				changed = true
			}
		}
	}
	return idom
}

func dominates(idom []int, dominator, block int) bool {
	for block > dominator {
		if idom[block] == unnumbered {
			return false
		}
		block = idom[block]
	}
	return block == dominator
}

func loopBody(predecessors [][]int, header int, tails []int) []int {
	inBody := make(map[int]bool)
	work := slices.Clone(tails)
	for len(work) > 0 {
		block := work[len(work)-1]
		work = work[:len(work)-1]
		if block == header || inBody[block] {
			continue
		}
		inBody[block] = true
		work = append(work, predecessors[block]...)
	}
	body := make([]int, 0, len(inBody))
	for block := range inBody {
		body = append(body, block)
	}
	return body
}

func naturalLoops(nodes []node, handlers []HandlerInput) ([]naturalLoop, CfgError) {
	if err := checkHandlers(len(nodes), handlers); err != nil {
		return nil, err
	}
	if !hasRetreatingEdge(nodes) {
		return nil, nil
	}
	order := reversePostorder(flowGraph(nodes, handlers))
	idom := immediateDominators(order.predecessors)
	tails := make(map[int][]int)
	for block, targets := range order.successors {
		for _, header := range targets {
			if header <= block && dominates(idom, header, block) {
				tails[header] = append(tails[header], block)
			}
		}
	}
	blockID := func(number int) BlockID {
		return nodes[order.blocks[number]].block.id
	}
	loops := make([]naturalLoop, 0, len(tails))
	for header, sources := range tails {
		numbers := loopBody(order.predecessors, header, sources)
		body := make([]BlockID, len(numbers))
		for index, number := range numbers {
			body[index] = blockID(number)
		}
		slices.Sort(body)
		loops = append(loops, naturalLoop{header: blockID(header), body: body})
	}
	slices.SortFunc(loops, func(a, b naturalLoop) int {
		return cmp.Compare(a.header, b.header)
	})
	return loops, nil
}
