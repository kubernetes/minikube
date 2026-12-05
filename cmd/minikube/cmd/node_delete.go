/*
Copyright 2020 The Kubernetes Authors All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cmd

import (
	"context"
	"time"

	"github.com/spf13/cobra"
	"k8s.io/minikube/cmd/minikube/cmd/flags"
	"k8s.io/minikube/pkg/minikube/config"
	"k8s.io/minikube/pkg/minikube/delete"
	"k8s.io/minikube/pkg/minikube/driver"
	"k8s.io/minikube/pkg/minikube/exit"
	"k8s.io/minikube/pkg/minikube/mustload"
	"k8s.io/minikube/pkg/minikube/node"
	"k8s.io/minikube/pkg/minikube/out"
	"k8s.io/minikube/pkg/minikube/reason"
	"k8s.io/minikube/pkg/minikube/style"
)

var nodeDeleteCmd = &cobra.Command{
	Use:     "delete NODE_NAME",
	Short:   "Deletes a node from a cluster.",
	Long:    "Deletes a node from a cluster.",
	Example: `  minikube node delete m02`,
	Run: func(_ *cobra.Command, args []string) {
		if len(args) == 0 {
			exit.Message(reason.Usage, "Usage: minikube node delete NODE_NAME")
		}

		options := flags.CommandOptions()
		name := args[0]
		cname := ClusterFlagValue()

		// Orphaned nodes (empty IP, usually from an interrupted `minikube node
		// add`) cannot be deleted through the Healthy path because the
		// apiserver preflight assumes a provisioned cluster. Dispatch to
		// node.Delete directly via the Partial loader so the stale entry is
		// still evicted from the profile. See kubernetes/minikube#9834.
		_, cc := mustload.Partial(cname, options)
		if target, _, rerr := node.Retrieve(*cc, name); rerr == nil && target.IP == "" {
			out.Step(style.DeletingHost, "Removing orphaned node {{.name}} from cluster {{.cluster}}", out.V{"name": name, "cluster": cc.Name})
			n, err := node.Delete(*cc, name, options)
			if err != nil {
				exit.Error(reason.GuestNodeDelete, "deleting node", err)
			}
			if driver.IsKIC(cc.Driver) {
				machineName := config.MachineName(*cc, *n)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				delete.PossibleLeftOvers(ctx, machineName, cc.Driver)
			}
			out.Step(style.Deleted, "Node {{.name}} was successfully deleted.", out.V{"name": name})
			return
		}

		co := mustload.Healthy(cname, options)
		out.Step(style.DeletingHost, "Deleting node {{.name}} from cluster {{.cluster}}", out.V{"name": name, "cluster": co.Config.Name})

		n, err := node.Delete(*co.Config, name, options)
		if err != nil {
			exit.Error(reason.GuestNodeDelete, "deleting node", err)
		}

		if driver.IsKIC(co.Config.Driver) {
			machineName := config.MachineName(*co.Config, *n)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			delete.PossibleLeftOvers(ctx, machineName, co.Config.Driver)
		}

		out.Step(style.Deleted, "Node {{.name}} was successfully deleted.", out.V{"name": name})
	},
}

func init() {
	nodeCmd.AddCommand(nodeDeleteCmd)
}
