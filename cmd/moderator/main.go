// Command moderator says who looks after the site: the people who read the reports, undo what somebody did
// across many places and suspend whoever abuses it. Nobody becomes one from the site, so that nobody can
// make themselves one: it is done here, with access to the database.
//
//	moderator grant -email someone@example.org
//	    makes the person who registered with that email a moderator (DATABASE_URL says which database).
//	moderator revoke -email someone@example.org
//	    takes the role away.
//	moderator list
//	    says who they are.
//
// A moderator sees, changes and manages every place, closed ones included, and sees who made each change by
// name: grant it to few people, and only to people who answer for what they do with it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/cespedes/cuevasysimas/internal/people"
	"github.com/cespedes/cuevasysimas/internal/platform/db"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: moderator grant -email ADDRESS | moderator revoke -email ADDRESS | moderator list")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	command := os.Args[1]
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	email := fs.String("email", "", "the email the person registered with")
	switch command {
	case "grant", "revoke", "list":
	default:
		usage()
	}
	_ = fs.Parse(os.Args[2:])
	if command != "list" && *email == "" {
		usage()
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(2)
	}
	ctx := context.Background()
	pool, err := db.NewPool(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect to the database:", err)
		os.Exit(1)
	}
	defer pool.Close()
	// The service needs no mail and no bot to give a role.
	service := people.NewService(pool, people.Config{}, nil, nil)
	if err := run(ctx, service, command, *email); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, service *people.Service, command, email string) error {
	switch command {
	case "list":
		list, err := service.Moderators(ctx)
		if err != nil {
			return err
		}
		for _, p := range list {
			fmt.Println(p.Name)
		}
		fmt.Println(len(list), "moderators")
		return nil
	}
	p, err := service.SetModerator(ctx, email, command == "grant")
	switch {
	case errors.Is(err, people.ErrNotFound):
		return errors.New("nobody has registered with that email")
	case errors.Is(err, people.ErrSuspended):
		return errors.New("that person is suspended: reinstate them first")
	case err != nil:
		return err
	}
	if command == "grant" {
		fmt.Println(p.Name, "is a moderator")
	} else {
		fmt.Println(p.Name, "is no longer a moderator")
	}
	return nil
}
