<?php

namespace App\View\Components {
    class Alert extends \Illuminate\View\Component
    {
        public function __construct(public string $type, public $message = null) {}

        public function render()
        {
            return 'components.alert';
        }
    }
}

namespace App\View\Components\Forms {
    class Input extends \Illuminate\View\Component
    {
        public function __construct(public string $name, public string $label = '') {}

        public function render()
        {
            return 'components.forms.input';
        }
    }
}

namespace Vendor\Package\Components {
    class Card extends \Illuminate\View\Component
    {
        public function __construct(public string $title) {}

        public function render()
        {
            return 'card';
        }
    }
}

namespace A {
    class B extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}

namespace A {
    class Bcde extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}

namespace Ab {
    class Cdefghijk extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}

namespace Medium\Segment00\Segment01\Segment02\Segment03\Segment04\Segment05\Segment06\Segment07\Segment08\Segment09\Segment10\Segment11 {
    class Widget extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}

namespace Large\Segment000\Segment001\Segment002\Segment003\Segment004\Segment005\Segment006\Segment007\Segment008\Segment009\Segment010\Segment011\Segment012\Segment013\Segment014\Segment015\Segment016\Segment017\Segment018\Segment019\Segment020\Segment021\Segment022\Segment023\Segment024\Segment025\Segment026\Segment027\Segment028\Segment029 {
    class Widget extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}

namespace Huge\Segment0000\Segment0001\Segment0002\Segment0003\Segment0004\Segment0005\Segment0006\Segment0007\Segment0008\Segment0009\Segment0010\Segment0011\Segment0012\Segment0013\Segment0014\Segment0015\Segment0016\Segment0017\Segment0018\Segment0019\Segment0020\Segment0021\Segment0022\Segment0023\Segment0024\Segment0025\Segment0026\Segment0027\Segment0028\Segment0029\Segment0030\Segment0031\Segment0032\Segment0033\Segment0034\Segment0035\Segment0036\Segment0037\Segment0038\Segment0039\Segment0040\Segment0041\Segment0042\Segment0043\Segment0044\Segment0045\Segment0046\Segment0047\Segment0048\Segment0049\Segment0050\Segment0051\Segment0052\Segment0053\Segment0054\Segment0055\Segment0056\Segment0057\Segment0058\Segment0059\Segment0060\Segment0061\Segment0062\Segment0063\Segment0064\Segment0065\Segment0066\Segment0067\Segment0068\Segment0069\Segment0070\Segment0071\Segment0072\Segment0073\Segment0074\Segment0075\Segment0076\Segment0077\Segment0078\Segment0079\Segment0080\Segment0081\Segment0082\Segment0083\Segment0084\Segment0085\Segment0086\Segment0087\Segment0088\Segment0089\Segment0090\Segment0091\Segment0092\Segment0093\Segment0094\Segment0095\Segment0096\Segment0097\Segment0098\Segment0099 {
    class Widget extends \Illuminate\View\Component
    {
        public function render()
        {
            return '';
        }
    }
}
