import onnx,onnxruntime as o,collections,numpy as np,json
from onnx import numpy_helper as h
m=onnx.load('nmp.onnx')
for x in list(m.graph.input)+list(m.graph.output): x.type.tensor_type.shape.dim[0].dim_value=1
onnx.save(m,'fix.onnx'); so=o.SessionOptions(); so.graph_optimization_level=o.GraphOptimizationLevel.ORT_ENABLE_BASIC; so.optimized_model_filepath='opt.onnx'
s=o.InferenceSession('fix.onnx',so); q=onnx.load('opt.onnx'); print(collections.Counter(n.op_type for n in q.graph.node))
def at(a):
    v=onnx.helper.get_attribute_value(a); return h.to_array(v).ravel().tolist() if isinstance(v,onnx.TensorProto) else v.decode() if isinstance(v,bytes) else list(v) if hasattr(v,'__iter__') and not isinstance(v,str) else v
W=open('w.bin','wb'); I={}; off=0
for i in q.graph.initializer:
    a=h.to_array(i); b=a.astype(np.float32).ravel(); I[i.name]=dict(shape=list(a.shape),off=off,n=b.size); W.write(b.tobytes()); off+=b.size
json.dump(dict(init=I,nodes=[dict(op=n.op_type,i=list(n.input),o=list(n.output),a={a.name:at(a) for a in n.attribute}) for n in q.graph.node],inp=q.graph.input[0].name,out=[x.name for x in q.graph.output]),open('g.json','w'))
import collections as C
for n in q.graph.node:
    if n.op_type in('Conv','Pad','Slice','Reshape','Unsqueeze','Transpose','ReduceSum','ReduceMin','ReduceMax','Concat','Where','Equal','Cast'): pass
print([ (n.op_type,{a.name:at(a) for a in n.attribute},[I[x]['shape'] if x in I else '-' for x in n.input]) for n in q.graph.node][:60:4])
x=(np.random.default_rng(1).normal(0,.05,43844)+.3*np.sin(2*np.pi*440*np.arange(43844)/22050)).astype(np.float32); x.tofile('x.bin'); r=s.run(None,{s.get_inputs()[0].name:x[None,:,None]})
for k,v in zip([z.name for z in s.get_outputs()],r): v.astype(np.float32).tofile('r_'+k.replace(':','_')); print(k,v.shape)
