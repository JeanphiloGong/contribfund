package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/JeanphiloGong/contribfund/internal/indexer"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dsn, url := os.Getenv("DATABASE_URL"), os.Getenv("AEVUM_RPC_URL")
	if dsn == "" || url == "" {
		return errors.New("DATABASE_URL and AEVUM_RPC_URL are required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	client, err := ethclient.DialContext(ctx, url)
	if err != nil {
		return err
	}
	defer client.Close()
	indexer.Worker{Pool: pool, RPC: client}.Run(ctx)
	return nil
}
