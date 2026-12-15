# k8s_CRD_prac
Playing a little bit around with k8s CRD. 

To install `kubebuilder`:
```bash
curl -L -o kubebuilder "https://go.kubebuilder.io/dl/latest/$(go env GOOS)/$(go env GOARCH)"
chmod +x kubebuilder && sudo mv kubebuilder /usr/local/bin/
```

To generate the boilerplate, do this:
```bash
kubebuilder init --domain trivago.com --repo github.com/parsaeisa/ai-agent-operator

kubebuilder create api --group ai --version v1alpha1 --kind AIAgent
```

With another domain (e.g. `parsaeisa.io`) it didn't work, idk why and I didn't actually care.

I ran these commands on GCP Cloud Shell, at first there was a connection problem, which I fixed with running this before running `kubebuilder init`:
```bash
export GOPROXY=https://goproxy.io,direct
kubebuilder init --domain trivago.com --repo github.com/parsaeisa/ai-agent-operator
```

When I called `kubebuilder create`, I was asked these questions:
```bash
INFO Create Resource [y/n] 
y
INFO Create Controller [y/n] 
y
```

After calling these two commands, developers change the files. 