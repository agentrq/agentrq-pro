// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditPlanCreate, AuditPlanSave and AuditPlanDelete are the audit lines
	// of a plan.
	AuditPlanCreate audit.Action = "admin.plan.create"
	AuditPlanSave   audit.Action = "admin.plan.save"
	AuditPlanDelete audit.Action = "admin.plan.delete"
	// AuditDecide is the one of what the organizations get that were there
	// before the add-on was turned on.
	AuditDecide audit.Action = "admin.plan.decide"
)

const (
	longestName, longestDescription = 64, 255
	// longestTrial is Stripe's, as is highestPrice, in cents.
	longestTrial, highestPrice = 730, 99_999_999
	mostAgents                 = 1_000_000
	// patience is how long Stripe has to take back what was not saved.
	patience = 15 * time.Second
)

// onPlan are where an organization that is on its plan stands.
var onPlan = []entity.Status{entity.StatusFree, entity.StatusTrial, entity.StatusActive, entity.StatusPastDue, entity.StatusUnpaid}

func (c *controller) Plans(ctx context.Context) (entity.Plans, error) {
	rows, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	counts, err := c.Repository.ListPlanCounts(ctx, mapper.StatusesToModel(onPlan...))
	if err != nil {
		return entity.Plans{}, err
	}
	undecided, reopened, err := c.Undecided(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	unknown, err := c.Repository.CountOfUnknownPrice(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	canceled, err := c.Repository.CountCanceled(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	ends, err := c.Repository.ListFreeEndings(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	over, err := c.Repository.ListFreeDeletions(ctx)
	if err != nil {
		return entity.Plans{}, err
	}
	out, on := entity.Plans{Lacks: c.Terms.Lacks(), Undecided: undecided, Reopened: reopened, UnknownPrice: unknown, Canceled: canceled, Deletes: c.Deletes}, mapper.PlanCountsToEntity(counts)
	// The first date comes first.
	all, kept, dates := mapper.FreeEndingsToEntity(ends)
	for _, d := range dates {
		// Those with another date for their data are of the same end.
		if d.EndsAt.Equal(dates[0].EndsAt) {
			out.FreeEnds.EndsAt, out.FreeEnds.Organizations = d.EndsAt, out.FreeEnds.Organizations+d.Organizations
		}
	}
	all += kept
	out.FreeEndsForAll = len(dates) > 0 && out.FreeEnds.Organizations == all
	on[entity.PlanFree] = all // of the same moment as the date
	// Whoever's plan has ended is seen to on its page.
	_, ended := mapper.FreeDeletionsToEntity(over)
	for _, row := range rows {
		p := mapper.PlanToEntity(row)
		if p.State == entity.PlanDeleted {
			continue
		}
		if p.ID == entity.PlanFree && on[p.ID] == 0 && undecided == 0 && len(ended) == 0 {
			// Nobody has it, and nobody can get it any more.
			continue
		}
		missing, err := c.missing(ctx, p)
		if err != nil {
			return entity.Plans{}, err
		}
		out.Plans = append(out.Plans, entity.PlanInUse{Plan: p, Organizations: on[p.ID], Missing: missing})
	}
	if !c.selling(rows) {
		out.Waiting, err = c.Repository.CountClosed(ctx, mapper.StatusesToModel(planless...))
	}
	return out, err
}

// missing is whether p is on sale without all its prices in the account in
// Stripe that is asked now.
func (c *controller) missing(ctx context.Context, p entity.Plan) (bool, error) {
	if p.State != entity.PlanOnSale {
		return false, nil
	}
	prices, err := c.unmade(ctx, p)
	return len(prices) > 0, err
}

// warnOfMissing says which plans have to be saved again before anybody can buy
// them.
func (c *controller) warnOfMissing(ctx context.Context) error {
	plans, err := c.Plans(ctx)
	if err != nil {
		return err
	}
	for _, p := range plans.Plans {
		if p.Missing {
			zlog.Warn().Int16("plan", p.ID).Str("name", p.Name).Msg("[stripe] this plan is on sale but not in this Stripe account: nobody can buy it until an admin saves it again")
		}
	}
	return nil
}

// checkPlan is what is wrong with p, which was before, beside its name's being
// another's.
func checkPlan(p, before entity.Plan) error {
	wrong := func(field, text string) error { return entity.WrongError{Field: field, Text: text} }
	if n := utf8.RuneCountInString(p.Name); n == 0 || n > longestName {
		return wrong("name", fmt.Sprintf("A name has 1 to %d characters.", longestName))
	}
	if utf8.RuneCountInString(p.Description) > longestDescription {
		return wrong("description", fmt.Sprintf("A description has up to %d characters.", longestDescription))
	}
	if p.Position < 0 {
		return wrong("position", "A place starts at 0.")
	}
	if p.AgentsIncluded < 0 || p.AgentsIncluded > mostAgents {
		return wrong("agentsIncluded", fmt.Sprintf("It is a number from 0 to %d.", mostAgents))
	}
	if p.AgentsMost < p.AgentsIncluded || p.AgentsMost > mostAgents {
		return wrong("agentsMost", fmt.Sprintf("It is at least the agent connections included, and at most %d.", mostAgents))
	}
	if p.Kind == entity.PlanGiven {
		if p.State != before.State || p.TrialDays != 0 || p.SeatMonth != 0 || p.SeatYear != 0 || p.AgentMonth != 0 || p.AgentYear != 0 {
			return wrong("state", before.Name+" is given by an admin: it has no price and no trial, and is never on sale.")
		}
		return nil
	}
	if p.State == 0 {
		return wrong("state", "A plan is a draft, on sale or not on sale.")
	}
	if p.State == entity.PlanDraft && before.State != entity.PlanDraft {
		return wrong("state", "A plan that was on sale is no draft again. Take it off sale instead.")
	}
	if p.TrialDays < 0 || p.TrialDays > longestTrial {
		return wrong("trialDays", fmt.Sprintf("A trial has 0 to %d days.", longestTrial))
	}
	for _, price := range []struct {
		field        string
		amount, seat int64
	}{
		{"seatMonth", p.SeatMonth, p.SeatMonth}, {"seatYear", p.SeatYear, p.SeatYear},
		{"agentMonth", p.AgentMonth, p.SeatMonth}, {"agentYear", p.AgentYear, p.SeatYear},
	} {
		if price.amount < 0 || price.amount > highestPrice {
			return wrong(price.field, "A price is from $0 to $999,999.99.")
		}
		if price.amount > 0 && price.seat == 0 {
			return wrong(price.field, "An additional agent connection has a price only where a user has one.")
		}
	}
	if p.State == entity.PlanOnSale && p.SeatMonth == 0 && p.SeatYear == 0 {
		return wrong("seatMonth", "A plan on sale has a price for each user, by the month or by the year.")
	}
	return nil
}

// checkName is whether another of the plans has p's name.
func checkName(ctx context.Context, r repository.Repository, p entity.Plan) error {
	rows, err := r.ListPlans(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if o := mapper.PlanToEntity(row); o.ID != p.ID && o.State != entity.PlanDeleted && strings.EqualFold(o.Name, p.Name) {
			return entity.WrongError{Field: "name", Text: "Another plan has this name."}
		}
	}
	return nil
}

// checkStops is ErrStops where p would be the first plan on sale, and more
// organizations stop working with it than the admin who saves it was told.
func (c *controller) checkStops(ctx context.Context, r repository.Repository, p, was entity.Plan) error {
	if !sells(p) || sells(was) || c.Terms.Lacks() != "" {
		return nil
	}
	rows, err := r.ListPlans(ctx)
	if err != nil || slices.ContainsFunc(plansOf(rows), sells) {
		return err
	}
	n, err := r.CountClosed(ctx, mapper.StatusesToModel(planless...))
	if err == nil && n > p.Warned {
		err = entity.ErrStops
	}
	return err
}

func trimmed(p entity.Plan) entity.Plan {
	p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
	return p
}

// changePlans runs steps in a transaction that no other change of a plan runs
// beside, on any server: Free's row, which is always there, is held.
func (c *controller) changePlans(ctx context.Context, steps func(repository.Repository) error) error {
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if err := r.HoldPlan(ctx, entity.PlanFree); err != nil {
			return err
		}
		return steps(r)
	})
}

func (c *controller) CreatePlan(ctx context.Context, p entity.Plan) error {
	p = trimmed(p)
	p.Kind, p.State, p.Revision = entity.PlanSold, entity.PlanDraft, 0
	if err := checkPlan(p, p); err != nil {
		return err
	}
	err := c.changePlans(ctx, func(r repository.Repository) error {
		if err := checkName(ctx, r, p); err != nil {
			return err
		}
		last, err := r.LastPlanID(ctx)
		if err != nil {
			return err
		}
		p.ID, p.Position = last+1, int(last)+1
		made, err := r.CreatePlan(ctx, mapper.PlanToModel(p, c.Now()))
		if err == nil && !made {
			err = entity.ErrChanged // an earlier release made one just now
		}
		return err
	})
	if err != nil {
		return err
	}
	audit.SuccessFromContext(ctx, AuditPlanCreate).Int16("plan", p.ID).Str("name", p.Name).Msg("a plan was made")
	return nil
}

// plan is the plan id, which is not deleted.
func (c *controller) plan(ctx context.Context, id int16) (entity.Plan, error) {
	row, err := c.Repository.GetPlan(ctx, id)
	p := mapper.PlanToEntity(row)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && p.State == entity.PlanDeleted) {
		return p, entity.ErrNoPlan
	}
	return p, err
}

func (c *controller) SavePlan(ctx context.Context, p entity.Plan) error {
	was, err := c.plan(ctx, p.ID)
	if err != nil {
		return err
	}
	if p = trimmed(p); p.Revision != was.Revision {
		return entity.ErrChanged
	}
	if p.Kind = was.Kind; p.Kind == entity.PlanGiven && p.State == 0 {
		p.State = was.State
	}
	if err := checkPlan(p, was); err != nil {
		return err
	}
	// Before Stripe is asked, and again where nobody can come in between.
	if err := checkName(ctx, c.Repository, p); err != nil {
		return err
	}
	if err := c.checkStops(ctx, c.Repository, p, was); err != nil {
		return err
	}
	if err := c.saveInStripe(ctx, p); err != nil {
		c.putBack(ctx, p.ID) // part of it may be done
		return err
	}
	err = c.changePlans(ctx, func(r repository.Repository) error {
		if err := checkName(ctx, r, p); err != nil {
			return err
		}
		if err := c.checkStops(ctx, r, p, was); err != nil {
			return err
		}
		if sells(p) && !sells(was) {
			// If none was on sale, nobody could keep their data meanwhile, and all
			// worked on: they have the full time anew. Whoever's data was
			// deleted could work again, and have some.
			rows, err := r.ListPlans(ctx)
			if err == nil && !slices.ContainsFunc(plansOf(rows), sells) {
				err = errors.Join(r.SaveCanceledAnew(ctx, c.Now()), r.SaveDeletedAgain(ctx, c.Now()))
			}
			if err != nil {
				return err
			}
		}
		saved, err := r.SavePlan(ctx, mapper.PlanToModel(p, c.Now()))
		if err == nil && !saved {
			err = entity.ErrChanged
		}
		return err
	})
	if err != nil {
		c.putBack(ctx, p.ID)
		return err
	}
	// A server that is starting may have written the names as they were stored
	// until now.
	c.rewrite(ctx, p)
	audit.SuccessFromContext(ctx, AuditPlanSave).Int16("plan", p.ID).Str("name", p.Name).Strs("changes", changes(was, p)).Msg("a plan was saved")
	if sells(p) != sells(was) {
		c.ReadClosed(ctx)
		c.canceledAnew(ctx)
		c.look()
	}
	return nil
}

// changes are the fields that differ, as "seatMonth: 2000 -> 2500".
func changes(was, is entity.Plan) []string {
	out := []string{}
	for _, f := range []struct {
		name    string
		was, is any
	}{
		{"name", was.Name, is.Name}, {"description", was.Description, is.Description}, {"state", was.State, is.State}, {"position", was.Position, is.Position},
		{"trialDays", was.TrialDays, is.TrialDays}, {"agentsIncluded", was.AgentsIncluded, is.AgentsIncluded}, {"agentsMost", was.AgentsMost, is.AgentsMost},
		{"seatMonth", was.SeatMonth, is.SeatMonth}, {"seatYear", was.SeatYear, is.SeatYear}, {"agentMonth", was.AgentMonth, is.AgentMonth}, {"agentYear", was.AgentYear, is.AgentYear},
	} {
		if f.was != f.is {
			out = append(out, fmt.Sprintf("%s: %v -> %v", f.name, f.was, f.is))
		}
	}
	return out
}

// putBack has Stripe hold the plan id as it is stored, after a save that Stripe
// had done, or a part of it, and that was not kept here.
func (c *controller) putBack(ctx context.Context, id int16) {
	// The save may have failed as its time was up.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
	defer cancel()
	if err := c.settle(ctx, id, c.saveInStripe); err != nil {
		zlog.Warn().Err(err).Int16("plan", id).Msg("[stripe] a plan may have another name in Stripe than here; saving it again puts it right")
	}
}

// settle has write give Stripe the plan id as it is stored, until no save came
// meanwhile. The products of a deleted one are archived.
func (c *controller) settle(ctx context.Context, id int16, write func(context.Context, entity.Plan) error) error {
	row, err := c.Repository.GetPlan(ctx, id)
	for tries := 0; err == nil; tries++ {
		if p := mapper.PlanToEntity(row); p.State == entity.PlanDeleted {
			err = c.archive(ctx, id)
		} else {
			err = write(ctx, p)
		}
		if err != nil {
			break
		}
		// One that was saved meanwhile must not have its name undone by this.
		wrote := row.Revision
		if row, err = c.Repository.GetPlan(ctx, id); err == nil && row.Revision == wrote {
			return nil
		}
		if tries == 2 {
			err = entity.ErrChanged
		}
	}
	return err
}

// rename writes the names of the plans' products in Stripe anew, as this
// release may word them another way than the one that made them. Only names are
// written: no price is made, and nobody's subscription changes.
func (c *controller) rename(ctx context.Context) {
	rows, err := c.Repository.ListPlans(ctx)
	if err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] the plans may have other names in Stripe than here; the next start, or saving one, puts them right")
	}
	for _, row := range rows {
		c.rewrite(ctx, mapper.PlanToEntity(row))
	}
}

// rewrite writes the names of p's products as it is stored, if it has any. One
// that cannot be written keeps no other from it.
func (c *controller) rewrite(ctx context.Context, p entity.Plan) {
	defer recovered.Log("[stripe] naming a plan in Stripe")
	// A draft is not in Stripe, and a deleted one is archived there.
	if p.State != entity.PlanOnSale && p.State != entity.PlanOffSale {
		return
	}
	if err := c.settle(ctx, p.ID, c.renameInStripe); err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Int16("plan", p.ID).Msg("[stripe] a plan may have another name in Stripe than here; the next start, or saving it, puts it right")
	}
}

// renameInStripe writes the names of the products that p has in Stripe, and
// nothing else of them.
func (c *controller) renameInStripe(ctx context.Context, p entity.Plan) error {
	rows, err := c.Repository.ListProducts(ctx, c.Service.Account(), p.ID)
	if err != nil {
		return err
	}
	for _, product := range mapper.ProductsToEntity(rows) {
		name, unit := productName(p, product.Item)
		if err := c.Service.RenameProduct(ctx, product.ID, name, unit); err != nil {
			return notSaved(err)
		}
	}
	return nil
}

// productName is what Stripe calls the product that p sells item by, and what
// it counts.
func productName(p entity.Plan, item entity.Item) (name, unit string) {
	if item == entity.ItemAgent {
		return p.Name + ", additional agent connection", "connection"
	}
	return p.Name, "user"
}

// nameProducts has Stripe call p's products by the plan's name as it is now.
func (c *controller) nameProducts(ctx context.Context, p entity.Plan, products map[entity.Item]string) error {
	for item, id := range products {
		name, unit := productName(p, item)
		if err := c.Service.SaveProduct(ctx, mapper.ProductToService(entity.Product{ID: id}, name, p.Description, unit)); err != nil {
			return notSaved(err)
		}
	}
	return nil
}

// saveInStripe has Stripe hold what p needs to be bought, and the plan's name
// as it is now. A draft is not in Stripe. All of it can be done again after it
// broke off: nothing is made twice.
func (c *controller) saveInStripe(ctx context.Context, p entity.Plan) error {
	if p.State == entity.PlanDraft {
		return nil // also when putting it on sale broke off before
	}
	products, err := c.products(ctx, p)
	if err != nil {
		return err
	}
	if err := c.nameProducts(ctx, p, products); err != nil {
		return err
	}
	if p.State != entity.PlanOnSale {
		return nil
	}
	return c.prices(ctx, p, products)
}

// products are the ids of the plan's products in Stripe. For a plan on sale
// those that are missing get one, which is stored before Stripe is asked.
func (c *controller) products(ctx context.Context, p entity.Plan) (map[entity.Item]string, error) {
	account := c.Service.Account()
	if p.State == entity.PlanOnSale {
		wanted := []entity.Product{{ID: c.NewID(), PlanID: p.ID, Item: entity.ItemSeat}}
		if p.AgentMonth > 0 || p.AgentYear > 0 {
			wanted = append(wanted, entity.Product{ID: c.NewID(), PlanID: p.ID, Item: entity.ItemAgent})
		}
		if err := c.Repository.CreateProducts(ctx, mapper.ProductsToModel(wanted, account, c.Now())); err != nil {
			return nil, err
		}
	}
	rows, err := c.Repository.ListProducts(ctx, account, p.ID)
	out := make(map[entity.Item]string, len(rows))
	for _, product := range mapper.ProductsToEntity(rows) {
		out[product.Item] = product.ID
	}
	return out, err
}

// prices has Stripe make the prices of p that it does not have. It is asked for
// each, whatever is stored: somebody may have changed one there. An earlier one
// stays, for who bought at it.
func (c *controller) prices(ctx context.Context, p entity.Plan, products map[entity.Item]string) error {
	for _, price := range wanted(p) {
		var err error
		if price.ID, err = c.Service.Price(ctx, mapper.PriceToService(price, products[price.Item])); err != nil {
			return notSaved(err)
		}
		if err := c.Repository.SavePrice(ctx, mapper.PriceToModel(price, c.Service.Account(), c.Now())); err != nil {
			return err
		}
	}
	return nil
}

// wanted are the prices that p is sold at, without their ids. Those of the
// agents come first: a price for a person that is stored promises them.
func wanted(p entity.Plan) (out []entity.Price) {
	for _, item := range []entity.Item{entity.ItemAgent, entity.ItemSeat} {
		for _, period := range []entity.Period{entity.PeriodMonth, entity.PeriodYear} {
			if price := priceOf(p, item, period); price.Amount > 0 {
				out = append(out, price)
			}
		}
	}
	return out
}

// priceOf is what item costs for period with p now, without its id.
func priceOf(p entity.Plan, item entity.Item, period entity.Period) entity.Price {
	price := entity.Price{PlanID: p.ID, Item: item, Period: period, Amount: p.Price(item, period)}
	if item == entity.ItemSeat {
		price.AgentAmount = p.Price(entity.ItemAgent, period)
	}
	return price
}

// unmade are the prices of p that were never made in the account in Stripe.
func (c *controller) unmade(ctx context.Context, p entity.Plan) ([]entity.Price, error) {
	rows, err := c.Repository.ListPricesOfPlan(ctx, c.Service.Account(), p.ID)
	if err != nil {
		return nil, err
	}
	have := mapper.PricesToEntity(rows)
	return slices.DeleteFunc(wanted(p), func(price entity.Price) bool { return made(have, price) }), nil
}

// made is whether one of have is price, whatever its id.
func made(have map[string]entity.Price, price entity.Price) bool {
	for _, h := range have {
		if h.ID = ""; h == price {
			return true
		}
	}
	return false
}

// notSaved is what an admin is told of err, Stripe's. The log has the rest.
func notSaved(err error) error {
	zlog.Warn().Err(err).Msg("[stripe] a plan could not be saved in Stripe")
	if errors.Is(err, service.ErrRefused) {
		return entity.ErrRefused
	}
	return entity.ErrNotSaved
}

func (c *controller) DeletePlan(ctx context.Context, id int16, revision int64) error {
	p, err := c.plan(ctx, id)
	if err != nil {
		return err
	}
	if p.Kind == entity.PlanGiven {
		return entity.StaysError{Plan: p.Name}
	}
	if p.Revision != revision {
		return entity.ErrChanged
	}
	sold := sells(p)
	p.State = entity.PlanDeleted
	err = c.changePlans(ctx, func(r repository.Repository) error {
		n, err := r.CountOfPlan(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return entity.ErrInUse
		}
		saved, err := r.SavePlan(ctx, mapper.PlanToModel(p, c.Now()))
		if err == nil && !saved {
			err = entity.ErrChanged
		}
		return err
	})
	if err != nil {
		return err
	}
	audit.SuccessFromContext(ctx, AuditPlanDelete).Int16("plan", id).Str("name", p.Name).Msg("a plan was deleted")
	if sold {
		c.ReadClosed(ctx)
	}
	// Only now: a plan that stays must not be off sale in Stripe. Without this
	// nobody can buy it either, as only this server sells it.
	if err := c.archive(ctx, id); err != nil {
		zlog.Warn().Err(err).Int16("plan", id).Msg("[stripe] a deleted plan is still active in Stripe; it can be archived there")
	}
	return nil
}

// archive has nobody buy the products of the plan id in Stripe.
func (c *controller) archive(ctx context.Context, id int16) error {
	rows, err := c.Repository.ListProducts(ctx, c.Service.Account(), id)
	if err != nil {
		return err
	}
	for _, product := range mapper.ProductsToEntity(rows) {
		if err := c.Service.ArchiveProduct(ctx, product.ID); err != nil {
			return err
		}
	}
	return nil
}
