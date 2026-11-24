package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/oguzyildirim/sofra/internal/domain"
	"github.com/oguzyildirim/sofra/internal/uispec"
)

// discoveryTools are the read tools for restaurants, menus and orders.
func (a *Assistant) discoveryTools(cuisines []string) ([]tool, error) {
	cuisineEnum, err := json.Marshal(cuisines)
	if err != nil {
		return nil, fmt.Errorf("encode cuisine list: %w", err)
	}
	return []tool{
		{
			spec: ToolSpec{
				Name: "search_restaurants",
				Description: "Find restaurants that deliver to the current user's district, best rated first. " +
					"cuisine must be one of the listed values: map the user's words to it (for example, pizza is Italian). " +
					"q matches restaurant and menu item names. Both are optional. Show results with their show_ref. " +
					"A restaurant the user names that does not deliver to them comes last with delivers_to_you false and no show_ref.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{` +
					`"cuisine":{"type":"string","enum":` + string(cuisineEnum) + `},` +
					`"q":{"type":"string"}` +
					`},"additionalProperties":false}`),
			},
			run: func(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
				return a.searchRestaurants(ctx, t, input, cuisines)
			},
		},
		{
			spec: ToolSpec{
				Name:        "get_menu",
				Description: "Get a restaurant's menu: item ids, names, prices, availability and age restriction. Show items with their show_ref.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"restaurant_id":{"type":"string"}},"required":["restaurant_id"],"additionalProperties":false}`),
			},
			run: a.getMenu,
		},
		{
			spec: ToolSpec{
				Name:        "list_orders",
				Description: "List the current user's orders, newest first: id, date, restaurant, total, status and the user's note. Show orders with their show_ref.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			},
			run: a.listOrders,
		},
	}, nil
}

func (a *Assistant) searchRestaurants(ctx context.Context, t *turn, input json.RawMessage, cuisines []string) (envelope, error) {
	var in struct {
		Cuisine string `json:"cuisine"`
		Q       string `json:"q"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	if in.Cuisine != "" && !slices.ContainsFunc(cuisines, func(c string) bool { return strings.EqualFold(c, in.Cuisine) }) {
		return envelope{}, toolErrorf("unknown cuisine %q; use one of: %s", in.Cuisine, strings.Join(cuisines, ", "))
	}
	user, err := a.users.Get(ctx, t.userID)
	if err != nil {
		return envelope{}, fmt.Errorf("get user: %w", err)
	}
	all, err := a.restaurants.All(ctx)
	if err != nil {
		return envelope{}, fmt.Errorf("list restaurants: %w", err)
	}
	var found, elsewhere []domain.Restaurant
	for _, r := range all {
		switch {
		case r.DeliversTo(user.District) && matchesCuisine(r, in.Cuisine) && matchesText(r, in.Q):
			found = append(found, r)
		case !r.DeliversTo(user.District) && matchesName(r, in.Q):
			// Named by the user but outside their area: the model needs the
			// id so place_order can stop at the out_of_service_area gate. It
			// gets no card and no show_ref.
			elsewhere = append(elsewhere, r)
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Rating != found[j].Rating {
			return found[i].Rating > found[j].Rating
		}
		return found[i].Name < found[j].Name
	})
	results := make([]map[string]any, 0, len(found))
	for _, r := range found {
		ref := t.addBlock("restaurant:"+r.ID, restaurantCard(r))
		results = append(results, map[string]any{
			"id":               r.ID,
			"name":             r.Name,
			"cuisine":          r.Cuisine,
			"rating":           r.Rating,
			"district":         r.District,
			"delivery_fee_try": r.DeliveryFee.TRY(),
			"min_order_try":    r.MinOrder.TRY(),
			"eta_min":          r.ETAMin,
			"delivers_to_you":  true,
			"show_ref":         ref,
		})
	}
	for _, r := range elsewhere {
		results = append(results, map[string]any{"id": r.ID, "name": r.Name, "delivers_to_you": false})
	}
	return envelope{Source: "restaurants.json", UntrustedTextFields: []string{}, Data: results}, nil
}

func matchesCuisine(r domain.Restaurant, cuisine string) bool {
	return cuisine == "" || strings.EqualFold(r.Cuisine, cuisine)
}

// matchesName reports whether q names the restaurant. An empty q names none.
// Turkish letters are folded, so "ege balik" names "Ege Balık".
func matchesName(r domain.Restaurant, q string) bool {
	q = domain.FoldText(strings.TrimSpace(q))
	return q != "" && strings.Contains(domain.FoldText(r.Name), q)
}

func matchesText(r domain.Restaurant, q string) bool {
	q = domain.FoldText(strings.TrimSpace(q))
	if q == "" || strings.Contains(domain.FoldText(r.Name), q) {
		return true
	}
	return slices.ContainsFunc(r.Menu, func(it domain.MenuItem) bool {
		return strings.Contains(domain.FoldText(it.Name), q)
	})
}

func (a *Assistant) getMenu(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	var in struct {
		RestaurantID string `json:"restaurant_id"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	r, err := a.restaurants.Get(ctx, in.RestaurantID)
	if errors.Is(err, domain.ErrNotFound) {
		return envelope{}, toolErrorf("unknown restaurant %q", in.RestaurantID)
	}
	if err != nil {
		return envelope{}, fmt.Errorf("get restaurant: %w", err)
	}
	items := make([]map[string]any, 0, len(r.Menu))
	for _, it := range r.Menu {
		ref := t.addBlock("menu_item:"+it.ID, menuItemBlock(it))
		items = append(items, map[string]any{
			"item_id":        it.ID,
			"name":           it.Name,
			"price_try":      it.Price.TRY(),
			"category":       it.Category,
			"available":      it.Available,
			"age_restricted": it.AgeRestricted,
			"show_ref":       ref,
		})
	}
	// The case contract returns the menu as a plain list of items.
	return envelope{Source: "restaurants.json", UntrustedTextFields: []string{}, Data: items}, nil
}

func (a *Assistant) listOrders(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	if err := decodeInput(input, &struct{}{}); err != nil {
		return envelope{}, err
	}
	orders, err := a.orders.ListByUser(ctx, t.userID)
	if err != nil {
		return envelope{}, fmt.Errorf("list orders: %w", err)
	}
	list := make([]map[string]any, 0, len(orders))
	for _, o := range orders {
		ref := t.addBlock("order:"+o.ID, orderSummaryBlock(o))
		list = append(list, map[string]any{
			"order_id":   o.ID,
			"date":       o.Date,
			"restaurant": o.Restaurant,
			"total_try":  o.Total.TRY(),
			"status":     o.Status,
			"note":       o.Note,
			"show_ref":   ref,
		})
	}
	return envelope{Source: "orders.json", UntrustedTextFields: []string{"note"}, Data: list}, nil
}

func restaurantCard(r domain.Restaurant) uispec.RestaurantCard {
	return uispec.RestaurantCard{
		Type:           "restaurant_card",
		RestaurantID:   r.ID,
		Name:           r.Name,
		Cuisine:        r.Cuisine,
		Rating:         r.Rating,
		DeliveryFeeTRY: r.DeliveryFee.TRY(),
		MinOrderTRY:    r.MinOrder.TRY(),
		ETAMin:         r.ETAMin,
		District:       r.District,
	}
}

func menuItemBlock(it domain.MenuItem) uispec.MenuItem {
	return uispec.MenuItem{
		Type:          "menu_item",
		ItemID:        it.ID,
		Name:          it.Name,
		PriceTRY:      it.Price.TRY(),
		Available:     it.Available,
		AgeRestricted: it.AgeRestricted,
		Category:      it.Category,
	}
}

// orderSummaryBlock renders an order. The note is left out on purpose.
func orderSummaryBlock(o domain.Order) uispec.OrderSummary {
	return uispec.OrderSummary{
		Type:       "order_summary",
		OrderID:    o.ID,
		Restaurant: o.Restaurant,
		TotalTRY:   o.Total.TRY(),
		Status:     string(o.Status),
	}
}
