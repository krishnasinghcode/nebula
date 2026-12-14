package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"vault/internal/api"
	"vault/internal/auth"
	"vault/internal/blob"
	"vault/internal/client"
	"vault/internal/store"
)

var version = "0.1.0-dev"

type cliOpts struct {
	endpoint string
	token    string
	output   string
}

func (o *cliOpts) newClient() (*client.Client, error) {
	return client.New(o.endpoint, o.token)
}

func newRootCmd() *cobra.Command {
	opts := &cliOpts{}
	root := &cobra.Command{
		Use:   "vault",
		Short: "Nebula Vault — local S3-compatible object storage CLI",
	}
	root.PersistentFlags().StringVar(&opts.endpoint, "endpoint", "http://127.0.0.1:9000", "Vault server endpoint")
	root.PersistentFlags().StringVar(&opts.token, "token", "", "Bearer token (defaults to ~/.vault/token)")
	root.PersistentFlags().StringVar(&opts.output, "output", "table", "Output format: table|json")

	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the vault version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "vault %s\n", version)
		},
	})

	root.AddCommand(newServeCmd())
	root.AddCommand(newBucketCmd(opts))
	root.AddCommand(newObjectCmd(opts))

	return root
}

func newServeCmd() *cobra.Command {
	var addr string
	var dataDir string
	var maxObjectSize int64
	var maxTotalBytes int64

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the Vault HTTP API server",
		RunE: func(cmd *cobra.Command, args []string) error {
			if dataDir == "" {
				var err error
				dataDir, err = auth.DefaultDataDir()
				if err != nil {
					return err
				}
			}
			tok, err := auth.LoadOrCreateToken(dataDir)
			if err != nil {
				return err
			}
			st, err := store.Open(filepath.Join(dataDir, "vault.db"))
			if err != nil {
				return err
			}
			defer st.Close()

			bs, err := blob.New(dataDir, maxObjectSize)
			if err != nil {
				return err
			}

			srv := api.New(api.Config{
				Store:         st,
				Blobs:         bs,
				Token:         tok,
				MaxTotalBytes: maxTotalBytes,
			})
			fmt.Fprintf(cmd.OutOrStdout(), "vault listening on http://%s (data: %s)\n", addr, dataDir)
			return http.ListenAndServe(addr, srv)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:9000", "Address to bind the HTTP server")
	cmd.Flags().StringVar(&dataDir, "data-dir", "", "Directory for Vault metadata and blobs (default ~/.vault)")
	cmd.Flags().Int64Var(&maxObjectSize, "max-object-size", 512*1024*1024, "Maximum single object size in bytes (0 = unlimited)")
	cmd.Flags().Int64Var(&maxTotalBytes, "max-total-bytes", 10*1024*1024*1024, "Total storage quota in bytes (0 = unlimited)")
	return cmd
}

func newBucketCmd(opts *cliOpts) *cobra.Command {
	bucketCmd := &cobra.Command{
		Use:   "bucket",
		Short: "Manage Vault buckets",
	}

	bucketCmd.AddCommand(&cobra.Command{
		Use:   "create <name>",
		Short: "Create a bucket",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			b, err := c.CreateBucket(args[0])
			if err != nil {
				return err
			}
			if opts.output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(b)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "created bucket %s\n", b.Name)
			return nil
		},
	})

	bucketCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List all buckets",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			buckets, err := c.ListBuckets()
			if err != nil {
				return err
			}
			if opts.output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(buckets)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tCREATED_AT")
			for _, b := range buckets {
				fmt.Fprintf(tw, "%s\t%s\n", b.Name, b.CreatedAt)
			}
			return tw.Flush()
		},
	})

	bucketCmd.AddCommand(&cobra.Command{
		Use:   "delete <name>",
		Short: "Delete an empty bucket",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			if err := c.DeleteBucket(args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted bucket %s\n", args[0])
			return nil
		},
	})

	return bucketCmd
}

func newObjectCmd(opts *cliOpts) *cobra.Command {
	objCmd := &cobra.Command{
		Use:   "object",
		Short: "Manage objects inside Vault buckets",
	}

	var contentType string
	putCmd := &cobra.Command{
		Use:   "put <bucket> <key> <file>",
		Short: "Upload a file to a bucket",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			var r io.Reader
			if args[2] == "-" {
				r = cmd.InOrStdin()
			} else {
				f, err := os.Open(args[2])
				if err != nil {
					return err
				}
				defer f.Close()
				r = f
			}
			meta, err := c.PutObject(args[0], args[1], r, contentType)
			if err != nil {
				return err
			}
			if opts.output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(meta)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "uploaded %s/%s (%d bytes, etag %s)\n", meta.Bucket, meta.Key, meta.Size, meta.ETag)
			return nil
		},
	}
	putCmd.Flags().StringVar(&contentType, "content-type", "", "Explicit Content-Type header")
	objCmd.AddCommand(putCmd)

	objCmd.AddCommand(&cobra.Command{
		Use:   "get <bucket> <key> <dest>",
		Short: "Download an object to a file (or '-' for stdout)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			if args[2] == "-" {
				return c.GetObject(args[0], args[1], cmd.OutOrStdout())
			}
			f, err := os.Create(args[2])
			if err != nil {
				return err
			}
			defer f.Close()
			if err := c.GetObject(args[0], args[1], f); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "downloaded %s/%s -> %s\n", args[0], args[1], args[2])
			return nil
		},
	})

	var prefix, delimiter string
	listCmd := &cobra.Command{
		Use:   "list <bucket>",
		Short: "List objects in a bucket",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			res, err := c.ListObjects(args[0], prefix, delimiter)
			if err != nil {
				return err
			}
			if opts.output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "KEY\tSIZE\tETAG\tUPDATED_AT")
			for _, cp := range res.CommonPrefixes {
				fmt.Fprintf(tw, "%s\t<PREFIX>\t-\t-\n", cp)
			}
			for _, o := range res.Objects {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", o.Key, o.Size, o.ETag[:12], o.UpdatedAt)
			}
			return tw.Flush()
		},
	}
	listCmd.Flags().StringVar(&prefix, "prefix", "", "Filter keys by prefix")
	listCmd.Flags().StringVar(&delimiter, "delimiter", "", "Group keys by delimiter (e.g. '/')")
	objCmd.AddCommand(listCmd)

	objCmd.AddCommand(&cobra.Command{
		Use:   "head <bucket> <key>",
		Short: "Show object metadata",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			hdr, err := c.HeadObject(args[0], args[1])
			if err != nil {
				return err
			}
			if opts.output == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(hdr)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Content-Type: %s\nContent-Length: %s\nETag: %s\nLast-Modified: %s\n",
				hdr.Get("Content-Type"), hdr.Get("Content-Length"), hdr.Get("ETag"), hdr.Get("Last-Modified"))
			return nil
		},
	})

	objCmd.AddCommand(&cobra.Command{
		Use:   "delete <bucket> <key>",
		Short: "Delete an object",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := opts.newClient()
			if err != nil {
				return err
			}
			if err := c.DeleteObject(args[0], args[1]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted %s/%s\n", args[0], args[1])
			return nil
		},
	})

	return objCmd
}

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
