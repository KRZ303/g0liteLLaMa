package tui

import (
	"reflect"
	"sync"

	"g0litellama/tui/apidata"
)

type wizardPlanCache struct {
	mu        sync.Mutex
	selection apidata.Selection
	plan      apidata.Plan
	valid     bool
}

func (c *wizardPlanCache) get(selection apidata.Selection) (apidata.Plan, bool) {
	if c == nil {
		return apidata.Plan{}, false
	}
	selection = apidata.NormalizeSelection(selection)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.valid || !reflect.DeepEqual(c.selection, selection) {
		return apidata.Plan{}, false
	}
	return c.plan, true
}

func (c *wizardPlanCache) put(selection apidata.Selection, plan apidata.Plan) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.selection = apidata.NormalizeSelection(selection)
	c.plan = plan
	c.valid = true
	c.mu.Unlock()
}

func (c *wizardPlanCache) invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.selection = apidata.Selection{}
	c.plan = apidata.Plan{}
	c.valid = false
	c.mu.Unlock()
}
